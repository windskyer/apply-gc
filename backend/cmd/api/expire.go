package main

import "context"

func (a *app) expireOrders(ctx context.Context) {
	tx, e := a.db.BeginTx(ctx, nil)
	if e != nil {
		return
	}
	defer tx.Rollback()
	rows, e := tx.QueryContext(ctx, `SELECT id FROM orders WHERE payment_status='pending' AND expires_at<=UTC_TIMESTAMP(6) ORDER BY id LIMIT 100 FOR UPDATE SKIP LOCKED`)
	if e != nil {
		return
	}
	ids := []string{}
	for rows.Next() {
		var id string
		if rows.Scan(&id) != nil {
			rows.Close()
			return
		}
		ids = append(ids, id)
	}
	e = rows.Err()
	rows.Close()
	if e != nil {
		return
	}
	for _, id := range ids {
		if _, e = tx.ExecContext(ctx, `UPDATE orders SET payment_status='expired' WHERE id=?`, id); e != nil {
			return
		}
		if _, e = tx.ExecContext(ctx, `UPDATE gift_cards SET order_id=NULL,reserved_until=NULL WHERE order_id=?`, id); e != nil {
			return
		}
	}
	tx.Commit()
}
