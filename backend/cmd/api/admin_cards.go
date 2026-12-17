package main

import (
	"database/sql"
	"net/http"
	"strconv"
)

type cardSummary struct {
	ID      string `json:"id"`
	Masked  string `json:"masked"`
	Status  string `json:"status"`
	OrderID string `json:"order_id"`
}

func (a *app) adminCards(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	product := q.Get("product_id")
	page, err := strconv.ParseInt(q.Get("page"), 10, 32)
	if product == "" || err != nil || page < 1 {
		fail(w, 400, "商品或页码无效")
		return
	}
	const size = 20
	rows, err := a.db.QueryContext(r.Context(), `SELECT c.id,c.ciphertext,COALESCE(c.order_id,''),
 CASE WHEN c.order_id IS NULL THEN 'available' WHEN o.delivery_status='delivered' THEN 'delivered' ELSE 'reserved' END
 FROM gift_cards c LEFT JOIN orders o ON o.id=c.order_id
 WHERE c.product_id=? ORDER BY c.id DESC LIMIT ? OFFSET ?`, product, size+1, (page-1)*size)
	if err != nil {
		fail(w, 500, "兑换码读取失败")
		return
	}
	defer rows.Close()
	cards := []cardSummary{}
	more := false
	for rows.Next() {
		if len(cards) == size {
			more = true
			break
		}
		var c cardSummary
		var encrypted string
		if err = rows.Scan(&c.ID, &encrypted, &c.OrderID, &c.Status); err != nil {
			fail(w, 500, "兑换码读取失败")
			return
		}
		code, e := a.decrypt(encrypted)
		if e != nil {
			fail(w, 500, "兑换码解密失败")
			return
		}
		chars := []rune(code)
		c.Masked = "••••"
		if len(chars) >= 8 {
			c.Masked += string(chars[len(chars)-4:])
		}
		cards = append(cards, c)
	}
	if rows.Err() != nil {
		fail(w, 500, "兑换码读取失败")
		return
	}
	reply(w, 200, map[string]any{"cards": cards, "more": more})
}

func cardTarget(w http.ResponseWriter, r *http.Request) (int64, string, bool) {
	var input struct {
		ProductID string `json:"product_id"`
	}
	if !decode(w, r, &input) {
		return 0, "", false
	}
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id < 1 || input.ProductID == "" {
		fail(w, 400, "兑换码编号或商品无效")
		return 0, "", false
	}
	return id, input.ProductID, true
}

func (a *app) revealCard(w http.ResponseWriter, r *http.Request) {
	id, product, ok := cardTarget(w, r)
	if !ok {
		return
	}
	var encrypted string
	err := a.db.QueryRowContext(r.Context(), "SELECT ciphertext FROM gift_cards WHERE id=? AND product_id=?", id, product).Scan(&encrypted)
	if err == sql.ErrNoRows {
		fail(w, 404, "兑换码不存在")
		return
	}
	if err != nil {
		fail(w, 500, "兑换码读取失败")
		return
	}
	code, err := a.decrypt(encrypted)
	if err != nil {
		fail(w, 500, "兑换码解密失败")
		return
	}
	reply(w, 200, map[string]string{"code": code})
}

func (a *app) deleteCard(w http.ResponseWriter, r *http.Request) {
	id, product, ok := cardTarget(w, r)
	if !ok {
		return
	}
	// Check allocation in the DELETE itself so a concurrent purchase wins safely.
	result, err := a.db.ExecContext(r.Context(), "DELETE FROM gift_cards WHERE id=? AND product_id=? AND order_id IS NULL", id, product)
	if err != nil {
		fail(w, 500, "删除失败")
		return
	}
	count, err := result.RowsAffected()
	if err != nil {
		fail(w, 500, "无法确认删除结果，请刷新")
		return
	}
	if count != 1 {
		fail(w, 409, "兑换码已被订单占用或不存在，请刷新列表")
		return
	}
	reply(w, 200, map[string]bool{"deleted": true})
}
