package main

import (
	"apply-gc/internal/logging"
	"database/sql"
	"errors"
	"net/http"
)

// Removing a completed order from the console preserves delivery and audit data.
func (a *app) deleteOrder(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	id := r.PathValue("id")
	logger := logging.From(ctx).With("order_id", id)
	tx, err := a.db.BeginTx(ctx, nil)
	if err != nil {
		logger.Error("order.delete_failed", "stage", "begin", "error", err)
		fail(w, 500, "删除失败")
		return
	}
	defer tx.Rollback()
	var status string
	err = tx.QueryRowContext(ctx, `SELECT payment_status FROM orders WHERE id=? FOR UPDATE`, id).Scan(&status)
	if errors.Is(err, sql.ErrNoRows) {
		fail(w, 404, "订单不存在")
		return
	}
	if err != nil {
		logger.Error("order.delete_failed", "stage", "read_order", "error", err)
		fail(w, 500, "删除失败")
		return
	}
	if status != "confirmed" && status != "rejected" && status != "expired" {
		fail(w, 409, "请先处理订单，待付款或待核实订单暂不能删除")
		return
	}
	result, err := tx.ExecContext(ctx, `UPDATE orders SET archived_at=UTC_TIMESTAMP(6) WHERE id=? AND archived_at IS NULL`, id)
	if err == nil && affected(result) > 0 {
		_, err = tx.ExecContext(ctx, `INSERT INTO audit_logs(order_id,action,actor) VALUES(?,'delete',0)`, id)
	}
	if err == nil {
		err = tx.Commit()
	}
	if err != nil {
		logger.Error("order.delete_failed", "stage", "save", "error", err)
		fail(w, 500, "删除失败")
		return
	}
	logger.Info("order.deleted_from_console")
	reply(w, 200, map[string]bool{"ok": true})
}

func (a *app) resendOrderMail(w http.ResponseWriter, r *http.Request) {
	if !mailConfigured() {
		fail(w, 503, "邮件服务未配置，请设置 RESEND_API_KEY 和 RESEND_FROM_EMAIL")
		return
	}
	ctx := r.Context()
	id := r.PathValue("id")
	logger := logging.From(ctx).With("order_id", id)
	tx, err := a.db.BeginTx(ctx, nil)
	if err != nil {
		logger.Error("mail.requeue_failed", "error", err)
		fail(w, 500, "提交失败")
		return
	}
	defer tx.Rollback()
	var payment, delivery, refund string
	err = tx.QueryRowContext(ctx, `SELECT payment_status,delivery_status,refund_status FROM orders WHERE id=? FOR UPDATE`, id).Scan(&payment, &delivery, &refund)
	if errors.Is(err, sql.ErrNoRows) {
		fail(w, 404, "订单不存在")
		return
	}
	if err != nil {
		logger.Error("mail.requeue_failed", "error", err)
		fail(w, 500, "提交失败")
		return
	}
	if refundBlocked(refund) {
		fail(w, 409, "退款订单不能补发")
		return
	}
	if payment != "confirmed" || delivery != "delivered" {
		fail(w, 409, "只能给已确认收款并发卡的订单发送邮件")
		return
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO jobs(order_id,kind) VALUES(?,'mail') ON DUPLICATE KEY UPDATE done=FALSE,attempts=0,next_at=UTC_TIMESTAMP(6)`, id)
	if err == nil {
		_, err = tx.ExecContext(ctx, `INSERT INTO audit_logs(order_id,action,actor) VALUES(?,'resend_mail',0)`, id)
	}
	if err == nil {
		err = tx.Commit()
	}
	if err != nil {
		logger.Error("mail.requeue_failed", "error", err)
		fail(w, 500, "提交失败")
		return
	}
	logger.Info("mail.queued")
	reply(w, 202, map[string]bool{"ok": true})
}
