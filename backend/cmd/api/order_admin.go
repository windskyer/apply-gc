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
