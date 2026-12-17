package main

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"html"
	"log/slog"
	"net/http"
	"net/mail"
	"strings"
	"time"
)

type restockRequest struct {
	ProductID string `json:"product_id"`
	Email     string `json:"email"`
	Quantity  int    `json:"quantity"`
}

func (a *app) reserveRestock(w http.ResponseWriter, r *http.Request) {
	var v restockRequest
	if !decode(w, r, &v) {
		return
	}
	v.Email = strings.TrimSpace(v.Email)
	addr, err := mail.ParseAddress(v.Email)
	if err != nil || addr.Address != v.Email || len(v.Email) > 254 || v.Quantity < 1 || v.Quantity > 99 || v.ProductID == "" {
		fail(w, 400, "请填写有效邮箱和 1～99 张的预约数量")
		return
	}
	if a.bot == "" || a.chat == "" {
		fail(w, 503, "暂未开放补货预约")
		return
	}
	ctx := r.Context()
	failed := func() { fail(w, 500, "预约失败，请稍后重试") }
	tx, err := a.db.BeginTx(ctx, nil)
	if err != nil {
		failed()
		return
	}
	defer tx.Rollback()
	// Serialize requests for this product before checking the rolling duplicate window.
	var name string
	var face, price int64
	err = tx.QueryRowContext(ctx, `SELECT name,face_usd,price_cents FROM products WHERE id=? AND active FOR UPDATE`, v.ProductID).Scan(&name, &face, &price)
	if errors.Is(err, sql.ErrNoRows) {
		fail(w, 404, "商品已下架")
		return
	}
	if err != nil {
		failed()
		return
	}
	var available, duplicate bool
	err = tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM gift_cards WHERE product_id=? AND order_id IS NULL),
 EXISTS(SELECT 1 FROM restock_requests WHERE product_id=? AND email=? AND created_at>UTC_TIMESTAMP(6)-INTERVAL 24 HOUR)`, v.ProductID, v.ProductID, v.Email).Scan(&available, &duplicate)
	if err != nil {
		failed()
		return
	}
	if available {
		fail(w, 409, "商品已有库存，请关闭窗口后直接购买")
		return
	}
	if !duplicate {
		_, err = tx.ExecContext(ctx, `INSERT INTO restock_requests(product_id,product_name,face_usd,price_cents,email,quantity,created_at,next_at) VALUES(?,?,?,?,?,?,UTC_TIMESTAMP(6),UTC_TIMESTAMP(6))`, v.ProductID, name, face, price, v.Email, v.Quantity)
		if err == nil {
			_, err = tx.ExecContext(ctx, `INSERT INTO restock_mail_queue(request_id,next_at) VALUES(LAST_INSERT_ID(),UTC_TIMESTAMP(6))`)
		}
		if err != nil {
			failed()
			return
		}
	}
	if tx.Commit() != nil {
		failed()
		return
	}
	reply(w, 200, map[string]bool{"ok": true})
}

type restockNotice struct {
	id, face, price int64
	name            string
	created         time.Time
	restockRequest
}

func (n restockNotice) text() string {
	total := n.price * int64(n.Quantity)
	return fmt.Sprintf(`<b>🔔 补货预约 · 待跟进</b>
🧾 预约编号: <code>R%d</code>
🕒 预约时间: %s（北京时间）

🎁 商品: <b>%s</b>
🏷 商品 ID: <code>%s</code>
🎫 面额与数量: $%d × %d 张
💵 参考单价: ¥%d.%02d
💰 参考总价: <b>¥%d.%02d</b>

📧 <b>客户邮箱:</b> <code>%s</code>

📌 <b>到货后请邮件通知客户下单</b>
仅登记需求，未收款、未锁定库存。`, n.id, n.completedAt(), html.EscapeString(n.name), html.EscapeString(n.ProductID), n.face, n.Quantity, n.price/100, n.price%100, total/100, total%100, html.EscapeString(n.Email))
}

func restockWorker(ctx context.Context, channel string, send func(context.Context) error) {
	tick := time.NewTicker(5 * time.Second)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
			if err := send(ctx); err != nil {
				slog.Error("restock.failed", "channel", channel, "error", err)
			}
		}
	}
}

func (a *app) sendRestock(ctx context.Context) error {
	tx, err := a.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var n restockNotice
	err = tx.QueryRowContext(ctx, `SELECT id,product_id,product_name,face_usd,price_cents,email,quantity,created_at FROM restock_requests WHERE next_at<=UTC_TIMESTAMP(6) ORDER BY next_at LIMIT 1 FOR UPDATE SKIP LOCKED`).Scan(&n.id, &n.ProductID, &n.name, &n.face, &n.price, &n.Email, &n.Quantity, &n.created)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	// Lease before sending so a slow Telegram call does not hold database locks.
	if _, err = tx.ExecContext(ctx, `UPDATE restock_requests SET next_at=UTC_TIMESTAMP(6)+INTERVAL 1 MINUTE WHERE id=?`, n.id); err != nil {
		return err
	}
	if err = tx.Commit(); err != nil {
		return err
	}
	if err = a.notifyRestock(ctx, n); err != nil {
		return err
	}
	_, err = a.db.ExecContext(ctx, `UPDATE restock_requests SET next_at=NULL WHERE id=?`, n.id)
	if err == nil {
		slog.Info("restock.sent", "reservation_id", n.id)
	}
	return err
}

func (a *app) notifyRestock(ctx context.Context, n restockNotice) error {
	return a.sendTelegramCard(ctx, map[string]any{"chat_id": a.chat, "parse_mode": "HTML", "text": n.text(), "link_preview_options": map[string]bool{"is_disabled": true}})
}

func (n restockNotice) completedAt() string {
	return n.created.In(time.FixedZone("CST", 8*3600)).Format("2006-01-02 15:04:05")
}

func (n restockNotice) sendConfirmation(ctx context.Context) error {
	total := n.price * int64(n.Quantity)
	type step struct {
		Number        int
		Title, Detail string
	}
	data := struct {
		mailBrand
		ID, Completed, Product, UnitPrice, Total, Note string
		Steps                                          []step
		Quantity                                       int
	}{
		mailBrand: mailBrand{Title: "补货预约已完成", Preheader: "您的补货需求已登记，请保留预约编号。", Intro: "您的需求已登记，当前无需付款。请保留预约编号，方便后续咨询。"},
		ID:        fmt.Sprintf("R%d", n.id), Completed: n.completedAt(), Product: n.name, Quantity: n.Quantity, Total: fmt.Sprintf("%d.%02d", total/100, total%100),
		UnitPrice: fmt.Sprintf("%d.%02d", n.price/100, n.price%100),
		Steps: []step{
			{1, "留意到货通知", "到货时间尚未确定，请留意预约邮箱中的商家通知。同一商品 24 小时内无需重复预约。"},
			{2, "到货后回商城下单", "预约不锁定库存或价格。请先核对商品面额、可售数量和最新售价，再提交订单。"},
		},
		Note: "礼品卡仅适用于美国地区 Apple 账户。如非本人预约，请忽略本邮件。",
	}
	body, err := renderMailTemplate("restock", data)
	if err != nil {
		return err
	}
	text := fmt.Sprintf("补货预约已完成 · %s\n%s\n预约完成时间：%s（北京时间）\n\n预约明细 · 等待补货\n商品：%s\n参考单价：¥%s / 张\n预约数量：%d 张\n参考总价：¥%s\n", data.ID, data.Intro, data.Completed, data.Product, data.UnitPrice, data.Quantity, data.Total)
	for _, step := range data.Steps {
		text += fmt.Sprintf("\n%d. %s\n%s\n", step.Number, step.Title, step.Detail)
	}
	text += "\n" + data.Note
	return sendMail(ctx, n.Email, "GC · 补货预约已完成 · "+data.ID, text, body)
}

func (a *app) sendRestockMail(ctx context.Context) error {
	tx, err := a.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var n restockNotice
	err = tx.QueryRowContext(ctx, `SELECT r.id,r.product_name,r.price_cents,r.email,r.quantity,r.created_at
 FROM restock_mail_queue q JOIN restock_requests r ON r.id=q.request_id
 WHERE q.next_at<=UTC_TIMESTAMP(6) AND q.attempts<6 ORDER BY q.next_at LIMIT 1 FOR UPDATE SKIP LOCKED`).Scan(&n.id, &n.name, &n.price, &n.Email, &n.Quantity, &n.created)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	if _, err = tx.ExecContext(ctx, `UPDATE restock_mail_queue SET next_at=TIMESTAMPADD(MINUTE,1 << attempts,UTC_TIMESTAMP(6)),attempts=attempts+1 WHERE request_id=?`, n.id); err != nil {
		return err
	}
	if err = tx.Commit(); err != nil {
		return err
	}
	if err = n.sendConfirmation(ctx); err != nil {
		return fmt.Errorf("reservation R%d: %w", n.id, err)
	}
	_, err = a.db.ExecContext(ctx, `DELETE FROM restock_mail_queue WHERE request_id=?`, n.id)
	return err
}
