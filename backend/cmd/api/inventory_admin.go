package main

import (
	"apply-gc/internal/logging"
	"net/http"
)

type adminProduct struct {
	ID         string `json:"id"`
	Name       string `json:"name"`
	FaceUSD    int    `json:"face_usd"`
	PriceCents int64  `json:"price_cents"`
	PaymentQR  string `json:"payment_qr"`
	Active     bool   `json:"active"`
	Stock      int64  `json:"stock"`
	Reserved   int64  `json:"reserved"`
	Delivered  int64  `json:"delivered"`
	Total      int64  `json:"total"`
}

// Count all products, including inactive ones; never return card secrets.
func (a *app) adminProducts(w http.ResponseWriter, r *http.Request) {
	rows, err := a.db.QueryContext(r.Context(), `SELECT p.id,p.name,p.face_usd,p.price_cents,p.payment_qr,p.active,COALESCE(s.available,0),COALESCE(s.reserved,0),COALESCE(s.delivered,0),COALESCE(s.total,0)
 FROM products p LEFT JOIN (
 SELECT c.product_id,COUNT(*) total,
 SUM(CASE WHEN c.order_id IS NULL THEN 1 ELSE 0 END) available,
 SUM(CASE WHEN c.order_id IS NOT NULL AND o.delivery_status<>'delivered' THEN 1 ELSE 0 END) reserved,
 SUM(CASE WHEN o.delivery_status='delivered' THEN 1 ELSE 0 END) delivered
 FROM gift_cards c LEFT JOIN orders o ON o.id=c.order_id GROUP BY c.product_id
 ) s ON s.product_id=p.id ORDER BY p.face_usd,p.id`)
	if err != nil {
		logging.From(r.Context()).Error("inventory.summary_failed", "stage", "query", "error", err)
		fail(w, 500, "库存概览读取失败")
		return
	}
	defer rows.Close()
	products := []adminProduct{}
	for rows.Next() {
		var p adminProduct
		if err = rows.Scan(&p.ID, &p.Name, &p.FaceUSD, &p.PriceCents, &p.PaymentQR, &p.Active, &p.Stock, &p.Reserved, &p.Delivered, &p.Total); err != nil {
			logging.From(r.Context()).Error("inventory.summary_failed", "stage", "scan", "error", err)
			fail(w, 500, "库存概览读取失败")
			return
		}
		products = append(products, p)
	}
	if err = rows.Err(); err != nil {
		logging.From(r.Context()).Error("inventory.summary_failed", "stage", "iterate", "error", err)
		fail(w, 500, "库存概览读取失败")
		return
	}
	reply(w, 200, products)
}
