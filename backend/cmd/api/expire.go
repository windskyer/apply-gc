package main

import (
	"context"
	"log/slog"
)

func (a *app) expireOrders(ctx context.Context) {
	tx, e := a.db.BeginTx(ctx, nil)
	if e != nil {
		slog.Error("orders.expire_failed", "error", e)
		return
	}
	defer tx.Rollback()
	rows, e := tx.QueryContext(ctx, `SELECT id FROM orders WHERE payment_status='pending' AND expires_at<=UTC_TIMESTAMP(6) ORDER BY id LIMIT 100 FOR UPDATE SKIP LOCKED`)
	if e != nil {
		slog.Error("orders.expire_failed", "error", e)
		return
	}
	ids := []string{}
	for rows.Next() {
		var id string
		if e = rows.Scan(&id); e != nil {
			rows.Close()
			slog.Error("orders.expire_failed", "stage", "scan", "error", e)
			return
		}
		ids = append(ids, id)
	}
	e = rows.Err()
	rows.Close()
	if e != nil {
		slog.Error("orders.expire_failed", "error", e)
		return
	}
	for _, id := range ids {
		if _, e = tx.ExecContext(ctx, `UPDATE orders SET payment_status='expired' WHERE id=?`, id); e != nil {
			slog.Error("orders.expire_failed", "order_id", id, "error", e)
			return
		}
		if _, e = tx.ExecContext(ctx, `UPDATE gift_cards SET order_id=NULL,reserved_until=NULL WHERE order_id=?`, id); e != nil {
			slog.Error("orders.expire_failed", "order_id", id, "error", e)
			return
		}
	}
	// Keep the payment claim open for manual review, but release stale holds.
	if _, e = tx.ExecContext(ctx, `UPDATE orders o JOIN gift_cards c ON c.order_id=o.id
		SET c.order_id=NULL,c.reserved_until=NULL
		WHERE o.payment_status='review' AND o.delivery_status='pending'
		AND o.expires_at<=UTC_TIMESTAMP(6)-INTERVAL 24 HOUR`); e != nil {
		slog.Error("orders.expire_failed", "stage", "review_holds", "error", e)
		return
	}
	if e = tx.Commit(); e != nil {
		slog.Error("orders.expire_failed", "stage", "commit", "error", e)
		return
	}
	if len(ids) > 0 {
		slog.Info("orders.expired", "count", len(ids))
	}
}
