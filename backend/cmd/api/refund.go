package main

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/go-sql-driver/mysql"
)

func refundBlocked(s string) bool { return s != "none" && s != "rejected" }

var refundReference = regexp.MustCompile(`^[a-zA-Z0-9_-]{6,64}$`)

type refundChange struct{ Action, Detail string }

func (v refundChange) allowed(state string) bool {
	switch v.Action {
	case "pending":
		return state == "none" && v.Detail != "" && utf8.RuneCountInString(v.Detail) <= 300
	case "approved":
		return state == "pending" && v.Detail == ""
	case "rejected":
		return state == "pending" && v.Detail != "" && utf8.RuneCountInString(v.Detail) <= 300
	case "refunded":
		return state == "approved" && refundReference.MatchString(v.Detail)
	}
	return false
}

func (a *app) requestRefund(w http.ResponseWriter, r *http.Request) {
	var v struct{ Reason string }
	if !decode(w, r, &v) {
		return
	}
	token := strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
	if token == "" {
		fail(w, 403, "请验证购买邮箱")
		return
	}
	a.refundResponse(w, r, refundChange{"pending", strings.TrimSpace(v.Reason)}, hash(token))
}
func (a *app) decideRefund(w http.ResponseWriter, r *http.Request) {
	var v refundChange
	if !decode(w, r, &v) {
		return
	}
	if v.Action == "pending" {
		fail(w, 400, "无效操作")
		return
	}
	v.Detail = strings.TrimSpace(v.Detail)
	a.refundResponse(w, r, v, "")
}

var invalidRefund = errors.New("退款状态或填写内容无效，请刷新后检查")
var verifyRefund = errors.New("请重新验证购买邮箱后申请退款")

func (a *app) refundResponse(w http.ResponseWriter, r *http.Request, v refundChange, token string) {
	err := a.changeRefund(r.Context(), r.PathValue("id"), v, token, 0)
	var me *mysql.MySQLError
	switch {
	case err == nil:
		reply(w, 200, map[string]string{"status": v.Action})
	case errors.Is(err, verifyRefund):
		fail(w, 403, err.Error())
	case errors.Is(err, invalidRefund), errors.Is(err, sql.ErrNoRows):
		fail(w, 409, invalidRefund.Error())
	case errors.As(err, &me) && me.Number == 1062:
		fail(w, 409, "重复申请或退款流水号已使用")
	default:
		slog.Error("refund.failed", "order_id", r.PathValue("id"))
		fail(w, 500, "退款操作失败")
	}
}

func (a *app) changeRefund(ctx context.Context, id string, v refundChange, token string, actor int64) error {
	tx, err := a.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var state, payment, delivery, stored string
	var amount int64
	var verified bool
	err = tx.QueryRowContext(ctx, `SELECT refund_status,payment_status,delivery_status,token_hash,amount_cents,COALESCE(verified_at>=UTC_TIMESTAMP(6)-INTERVAL 30 MINUTE,0) FROM orders WHERE id=? FOR UPDATE`, id).Scan(&state, &payment, &delivery, &stored, &amount, &verified)
	if err != nil {
		return err
	}
	if v.Action == "pending" && (!verified || stored != token) {
		return verifyRefund
	}
	if !v.allowed(state) || (payment != "review" && payment != "confirmed") {
		return invalidRefund
	}
	job := "refund_mail"
	switch v.Action {
	case "pending":
		job = "refund_tg"
		_, err = tx.ExecContext(ctx, `INSERT INTO refunds(order_id,amount_cents,reason) VALUES(?,?,?)`, id, amount, v.Detail)
	case "approved", "rejected":
		_, err = tx.ExecContext(ctx, `UPDATE refunds SET decision=?,reviewed_at=UTC_TIMESTAMP(6) WHERE order_id=?`, v.Detail, id)
	case "refunded":
		_, err = tx.ExecContext(ctx, `UPDATE refunds SET reference=?,refunded_at=UTC_TIMESTAMP(6) WHERE order_id=?`, v.Detail, id)
	}
	if err != nil {
		return err
	}
	// Approval records that the original payment was checked. Never recycle exposed cards.
	if v.Action == "approved" && payment == "review" {
		if _, err = tx.ExecContext(ctx, `UPDATE orders SET payment_status='confirmed',reviewed_by=? WHERE id=?`, actor, id); err != nil {
			return err
		}
		if delivery == "pending" {
			if _, err = tx.ExecContext(ctx, `UPDATE gift_cards SET order_id=NULL,reserved_until=NULL WHERE order_id=?`, id); err != nil {
				return err
			}
		}
	}
	if _, err = tx.ExecContext(ctx, `UPDATE orders SET refund_status=? WHERE id=?`, v.Action, id); err != nil {
		return err
	}
	if _, err = tx.ExecContext(ctx, `INSERT INTO audit_logs(order_id,action,actor) VALUES(?,?,?)`, id, "refund_"+v.Action, actor); err != nil {
		return err
	}
	if v.Action != "approved" {
		if _, err = tx.ExecContext(ctx, `INSERT INTO jobs(order_id,kind) VALUES(?,?)`, id, job); err != nil {
			return err
		}
	}
	if err = queueEdits(ctx, tx, id); err != nil {
		return err
	}
	return tx.Commit()
}

func (a *app) adminRefunds(w http.ResponseWriter, r *http.Request) {
	rows, err := a.db.QueryContext(r.Context(), `SELECT o.id,o.email,o.delivery_status,o.refund_status,f.amount_cents,f.reason,f.decision,COALESCE(f.reference,''),f.created_at FROM refunds f JOIN orders o ON f.order_id=o.id ORDER BY o.refund_status IN ('pending','approved') DESC,f.created_at DESC`)
	if err != nil {
		fail(w, 500, "退款查询失败")
		return
	}
	defer rows.Close()
	type item struct {
		ID, Email, Delivery, Status string
		Amount                      int64
		Reason, Decision, Reference string
		Created                     time.Time
	}
	list := []item{}
	for rows.Next() {
		var i item
		if rows.Scan(&i.ID, &i.Email, &i.Delivery, &i.Status, &i.Amount, &i.Reason, &i.Decision, &i.Reference, &i.Created) != nil {
			fail(w, 500, "退款读取失败")
			return
		}
		list = append(list, i)
	}
	if rows.Err() != nil {
		fail(w, 500, "退款读取失败")
		return
	}
	reply(w, 200, list)
}

func (a *app) sendRefundJob(ctx context.Context) {
	tx, err := a.db.BeginTx(ctx, nil)
	if err != nil {
		return
	}
	defer tx.Rollback()
	var jid, amount int64
	var kind, id, email, state, reason, decision, delivery string
	err = tx.QueryRowContext(ctx, `SELECT j.id,j.kind,o.id,o.email,o.refund_status,f.amount_cents,f.reason,f.decision,o.delivery_status FROM jobs j JOIN orders o ON o.id=j.order_id JOIN refunds f ON f.order_id=o.id WHERE ((j.kind='refund_tg' AND ? AND o.refund_status='pending') OR (j.kind='refund_mail' AND ?)) AND NOT j.done AND j.next_at<=UTC_TIMESTAMP(6) ORDER BY j.id LIMIT 1 FOR UPDATE SKIP LOCKED`, a.bot != "" && a.chat != "", mailConfigured()).Scan(&jid, &kind, &id, &email, &state, &amount, &reason, &decision, &delivery)
	if err != nil {
		if !errors.Is(err, sql.ErrNoRows) {
			slog.Error("refund_job.read_failed", "error", err)
		}
		return
	}
	body := fmt.Sprintf("订单 %s · 全额退款 ¥%d.%02d", id, amount/100, amount%100)
	if kind == "refund_tg" {
		body += "\n" + map[string]string{"delivered": "已发卡", "pending": "未发卡"}[delivery] + "\n买家说明：" + reason + "\n请核实微信到账及卡密状态后审批。"
		buttons := [][]map[string]string{{{"text": "已核实，同意退款", "callback_data": "rf:approved:" + id}, {"text": "驳回（未核实到账）", "callback_data": "rf:rejected:" + id}}}
		var sent sentMessage
		err = a.telegramCall(ctx, "sendMessage", map[string]any{"chat_id": a.chat, "text": body, "reply_markup": map[string]any{"inline_keyboard": buttons}}, &sent)
		if err == nil {
			err = sent.save(ctx, tx, a.chat, id, true)
		}
	} else {
		if state == "refunded" {
			body += "\n商家已完成退款，请核对微信账单。"
		} else {
			body += "\n退款申请未通过，原因：" + decision
		}
		err = sendMail(ctx, email, "订单退款处理结果", body)
	}
	if err != nil {
		slog.Warn("refund_job.retry", "order_id", id, "kind", kind)
	}
	if _, e := tx.ExecContext(ctx, `UPDATE jobs SET done=?,attempts=attempts+1,next_at=UTC_TIMESTAMP(6)+INTERVAL 5 MINUTE WHERE id=?`, err == nil, jid); e != nil {
		return
	}
	if tx.Commit() != nil {
		slog.Error("refund_job.commit_failed", "order_id", id)
	}
}
