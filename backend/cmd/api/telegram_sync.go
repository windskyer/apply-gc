package main

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"html"
	"log/slog"
	"strings"
	"time"
)

type sentMessage struct {
	ID    int64 `json:"message_id"`
	Photo bool  `json:"-"`
}

func (m sentMessage) save(ctx context.Context, tx *sql.Tx, chat, id string, refund bool) error {
	if m.ID <= 0 {
		return errors.New("missing Telegram message ID")
	}
	_, err := tx.ExecContext(ctx, `INSERT INTO telegram_messages(chat_id,message_id,order_id,photo,is_refund) VALUES(?,?,?,?,?)`, chat, m.ID, id, m.Photo, refund)
	return err
}

// The order lock serializes notifications with review and refund transitions.
func queueEdits(ctx context.Context, tx *sql.Tx, id string) error {
	_, err := tx.ExecContext(ctx, `UPDATE telegram_messages SET revision=revision+1,next_at=UTC_TIMESTAMP(6) WHERE order_id=?`, id)
	return err
}

// A callback can be the first time we learn the ID of a pre-migration message.
func (a *app) trackCallback(ctx context.Context, c telegramCallback, id string, refund bool) {
	if c.Message.ID <= 0 {
		return
	}
	_, err := a.db.ExecContext(ctx, `INSERT INTO telegram_messages(chat_id,message_id,order_id,photo,is_refund,next_at) VALUES(?,?,?,?,?,UTC_TIMESTAMP(6)) ON DUPLICATE KEY UPDATE revision=revision`, a.chat, c.Message.ID, id, len(c.Message.Photo) > 0, refund)
	if err != nil {
		slog.Error("telegram_callback.track_failed", "order_id", id, "error", err)
	}
}

type telegramEdit struct {
	sentMessage
	revision, amount, actor                  int64
	refundCard                               bool
	id, name, email, payment, refund, action string
	at                                       sql.NullTime
}

func (e telegramEdit) payload(chat string) (string, map[string]any) {
	method, field := "editMessageText", "text"
	if e.Photo {
		method, field = "editMessageCaption", "caption"
	}
	p := map[string]any{"chat_id": chat, "message_id": e.ID, "parse_mode": "HTML", "reply_markup": map[string]any{"inline_keyboard": [][]any{}}}
	var body string
	if e.refund == "refunded" {
		body = fmt.Sprintf(`✅ <b>已全额退款</b>

💰 退款金额　<b>¥%d.%02d</b>
🧾 订单号　<code>%s</code>
🎁 商　品　%s`, e.amount/100, e.amount%100, html.EscapeString(e.id), html.EscapeString(e.name))
	} else if refundBlocked(e.refund) || e.refundCard {
		status := map[string]struct{ title, guide string }{
			"pending":  {"🟠 退款审核中", "发卡及兑换码查看已暂停，请在退款申请消息中审核。"},
			"approved": {"🟡 退款已批准", "请在微信人工退款，完成后到后台登记退款流水号。"},
			"rejected": {"❌ 退款申请已驳回", "订单已恢复正常处理。"},
		}[e.refund]
		body = fmt.Sprintf(`<b>%s · GC</b>
💰 申请金额　<b>¥ %d.%02d</b>

🧾 订单号　<code>%s</code>
🎁 商品　%s

%s`, status.title, e.amount/100, e.amount%100, html.EscapeString(e.id), html.EscapeString(e.name), status.guide)
	} else {
		body = telegramOrderText(e.id, e.name, e.email, e.amount, e.payment, e.actor, mailConfigured())
		if e.payment == "review" {
			p["reply_markup"] = telegramOrderPayload(chat, e.id, e.name, e.email, e.amount)["reply_markup"]
		}
	}
	if e.at.Valid {
		source := "管理后台"
		if e.action == "refund_pending" {
			source = "买家申请"
		} else if e.actor != 0 {
			source = "Telegram"
		}
		stamp := e.at.Time.In(time.FixedZone("CST", 8*3600)).Format("2006-01-02 15:04:05")
		body += "\n\n⚙️ <i>操作来源：" + source + "</i>\n🕒 <i>北京时间：" + stamp + "</i>"
	}
	p[field] = body
	return method, p
}

func (a *app) editWorker(ctx context.Context) {
	if a.bot == "" || a.chat == "" {
		return
	}
	tick := time.NewTicker(time.Second)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
			for i := 0; i < 10; i++ {
				if !a.syncNext(ctx) {
					break
				}
			}
		}
	}
}

// Read the live state without holding an order lock during the network call.
// A concurrent transition increments revision and keeps the new edit pending.
func (a *app) syncNext(ctx context.Context) bool {
	var e telegramEdit
	err := a.db.QueryRowContext(ctx, `SELECT m.message_id,m.photo,m.is_refund,m.revision,o.id,p.name,o.email,o.amount_cents,o.payment_status,o.refund_status,COALESCE(l.actor,0),COALESCE(l.action,''),l.created_at
 FROM telegram_messages m JOIN orders o ON o.id=m.order_id JOIN products p ON p.id=o.product_id
 LEFT JOIN audit_logs l ON l.id=(SELECT MAX(x.id) FROM audit_logs x WHERE x.order_id=o.id AND
   IF(m.is_refund OR o.refund_status IN ('pending','approved','refunded'),
      x.action IN ('refund_pending','refund_approved','refund_rejected','refund_refunded'),
      x.action IN ('confirm','reject')))
 WHERE m.chat_id=? AND m.next_at<=UTC_TIMESTAMP(6) ORDER BY m.next_at,m.message_id LIMIT 1`, a.chat).Scan(&e.ID, &e.Photo, &e.refundCard, &e.revision, &e.id, &e.name, &e.email, &e.amount, &e.payment, &e.refund, &e.actor, &e.action, &e.at)
	if err != nil {
		if !errors.Is(err, sql.ErrNoRows) {
			slog.Error("telegram_edit.read_failed", "error", err)
		}
		return false
	}
	method, p := e.payload(a.chat)
	err = a.telegramCall(ctx, method, p, nil)
	retry := err != nil && !strings.Contains(err.Error(), "message is not modified")
	if retry {
		slog.Warn("telegram_edit.failed", "order_id", e.id, "message_id", e.ID, "error", err)
		if strings.Contains(err.Error(), "message to edit not found") {
			retry = false
		}
	}
	_, err = a.db.ExecContext(ctx, `UPDATE telegram_messages SET next_at=IF(?,UTC_TIMESTAMP(6)+INTERVAL 60 SECOND,NULL) WHERE chat_id=? AND message_id=? AND revision=?`, retry, a.chat, e.ID, e.revision)
	if err != nil {
		slog.Error("telegram_edit.save_failed", "error", err)
		return false
	}
	return true
}
