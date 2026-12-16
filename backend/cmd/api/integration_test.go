package main

import (
	"apply-gc/migrations"
	"context"
	"crypto/aes"
	"crypto/cipher"
	"database/sql"
	"encoding/json"
	"github.com/go-sql-driver/mysql"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"
)

// TEST_MYSQL_DSN must use a test server account allowed to create and drop test databases.
func TestPurchaseTransaction(t *testing.T) {
	url := os.Getenv("TEST_MYSQL_DSN")
	if url == "" {
		t.Skip("TEST_MYSQL_DSN not set")
	}
	ctx := context.Background()
	cfg, e := mysql.ParseDSN(url)
	if e != nil {
		t.Fatal(e)
	}
	root, e := sql.Open("mysql", cfg.FormatDSN())
	if e != nil {
		t.Fatal(e)
	}
	defer root.Close()
	schema := "test_" + random()[:12]
	if _, e = root.ExecContext(ctx, "CREATE DATABASE "+schema); e != nil {
		t.Fatal(e)
	}
	defer root.ExecContext(ctx, "DROP DATABASE "+schema)
	cfg.DBName = schema
	cfg.ParseTime = true
	cfg.Loc = time.UTC
	cfg.Params = map[string]string{"time_zone": "'+00:00'"}
	db, e := sql.Open("mysql", cfg.FormatDSN())
	if e != nil {
		t.Fatal(e)
	}
	defer db.Close()
	if e = migrations.Apply(ctx, db); e != nil {
		t.Fatal(e)
	}
	if e = migrations.Apply(ctx, db); e != nil {
		t.Fatal("idempotent migration: ", e)
	}
	b, _ := aes.NewCipher(make([]byte, 32))
	box, _ := cipher.NewGCM(b)
	a := &app{db: db, box: box}
	if _, e = db.ExecContext(ctx, `INSERT INTO products(id,name,face_usd,price_cents,active,payment_qr) VALUES('us25','Apple US $25',25,19000,true,'/qr/us25.png')`); e != nil {
		t.Fatal(e)
	}
	if _, e = db.ExecContext(ctx, `INSERT INTO gift_cards(product_id,ciphertext,fingerprint) VALUES('us25',?,?)`, a.encrypt("TEST-CARD"), hash("TEST-CARD")); e != nil {
		t.Fatal(e)
	}
	create := func() *httptest.ResponseRecorder {
		r := httptest.NewRequest("POST", "/api/orders", strings.NewReader(`{"product_id":"us25","email":"test@example.com","quantity":1}`))
		w := httptest.NewRecorder()
		a.create(w, r)
		return w
	}
	w := create()
	if w.Code != 201 {
		t.Fatalf("create: %d %s", w.Code, w.Body.String())
	}
	var order map[string]string
	json.Unmarshal(w.Body.Bytes(), &order)
	if w = create(); w.Code != 409 {
		t.Fatalf("oversell: %d", w.Code)
	}
	r := httptest.NewRequest("POST", "/api/orders/x/paid-notice", nil)
	r.SetPathValue("id", order["id"])
	r.Header.Set("Authorization", "Bearer "+order["access_token"])
	w = httptest.NewRecorder()
	a.notice(w, r)
	if w.Code != 200 {
		t.Fatalf("notice: %s", w.Body.String())
	}
	v := review{OrderID: order["id"], Action: "confirm", Actor: 1}
	if e = a.review(ctx, v); e != nil {
		t.Fatal(e)
	}
	if e = a.review(ctx, v); e != nil {
		t.Fatal(e)
	}
	var count int
	if e = db.QueryRowContext(ctx, `SELECT count(*) FROM audit_logs WHERE order_id=?`, order["id"]).Scan(&count); e != nil || count != 1 {
		t.Fatalf("duplicate confirmation: count=%d err=%v", count, e)
	}
	r = httptest.NewRequest("GET", "/api/orders/x", nil)
	r.SetPathValue("id", order["id"])
	r.Header.Set("Authorization", "Bearer "+order["access_token"])
	w = httptest.NewRecorder()
	a.order(w, r)
	var result struct {
		Cards []string `json:"cards"`
	}
	json.Unmarshal(w.Body.Bytes(), &result)
	if w.Code != 200 || len(result.Cards) != 1 || result.Cards[0] != "TEST-CARD" {
		t.Fatalf("delivery failed: %s", w.Body.String())
	}
	// Console deletion is idempotent and must preserve the buyer's delivered cards.
	for i := 0; i < 2; i++ {
		deletion := httptest.NewRequest("POST", "/api/admin/orders/"+order["id"]+"/delete", nil)
		deletion.SetPathValue("id", order["id"])
		deleted := httptest.NewRecorder()
		a.deleteOrder(deleted, deletion)
		if deleted.Code != 200 {
			t.Fatalf("delete: %d %s", deleted.Code, deleted.Body.String())
		}
	}
	var archived bool
	if e = db.QueryRowContext(ctx, `SELECT archived_at IS NOT NULL FROM orders WHERE id=?`, order["id"]).Scan(&archived); e != nil || !archived {
		t.Fatalf("not archived: %v", e)
	}
	if e = db.QueryRowContext(ctx, `SELECT count(*) FROM audit_logs WHERE order_id=? AND action='delete'`, order["id"]).Scan(&count); e != nil || count != 1 {
		t.Fatalf("delete audit count=%d err=%v", count, e)
	}
	stillAccessible := httptest.NewRecorder()
	a.order(stillAccessible, r)
	if stillAccessible.Code != 200 || !strings.Contains(stillAccessible.Body.String(), "TEST-CARD") {
		t.Fatal("delete lost delivered card access")
	}
	listed := httptest.NewRecorder()
	a.adminOrders(listed, httptest.NewRequest("GET", "/api/admin/orders", nil))
	if listed.Code != 200 || strings.Contains(listed.Body.String(), order["id"]) {
		t.Fatal("archived order still listed")
	}
	r.Header.Set("Authorization", "Bearer invalid")
	w = httptest.NewRecorder()
	a.order(w, r)
	if w.Code != 404 {
		t.Fatal("unauthorized card disclosure")
	}
	// Rejected reviews and expired unpaid orders both release their reserved cards.
	if _, e = db.ExecContext(ctx, `INSERT INTO gift_cards(product_id,ciphertext,fingerprint) VALUES('us25',?,?)`, a.encrypt("SECOND-CARD"), hash("SECOND-CARD")); e != nil {
		t.Fatal(e)
	}
	w = create()
	if w.Code != 201 {
		t.Fatal(w.Body.String())
	}
	json.Unmarshal(w.Body.Bytes(), &order)
	r = httptest.NewRequest("POST", "/", nil)
	r.SetPathValue("id", order["id"])
	r.Header.Set("Authorization", "Bearer "+order["access_token"])
	w = httptest.NewRecorder()
	a.notice(w, r)
	if w.Code != 200 {
		t.Fatal(w.Body.String())
	}
	if e = a.review(ctx, review{OrderID: order["id"], Action: "reject", Actor: 1}); e != nil {
		t.Fatal(e)
	}
	w = create()
	if w.Code != 201 {
		t.Fatalf("rejected inventory not released: %s", w.Body.String())
	}
	json.Unmarshal(w.Body.Bytes(), &order)
	if _, e = db.ExecContext(ctx, `UPDATE orders SET expires_at=UTC_TIMESTAMP(6)-INTERVAL 1 MINUTE WHERE id=?`, order["id"]); e != nil {
		t.Fatal(e)
	}
	a.expireOrders(ctx)
	w = create()
	if w.Code != 201 {
		t.Fatalf("expired inventory not released: %s", w.Body.String())
	}
	var pending map[string]string
	if e = json.Unmarshal(w.Body.Bytes(), &pending); e != nil {
		t.Fatal(e)
	}
	deletion := httptest.NewRequest("POST", "/", nil)
	deletion.SetPathValue("id", pending["id"])
	deleted := httptest.NewRecorder()
	a.deleteOrder(deleted, deletion)
	if deleted.Code != 409 {
		t.Fatalf("pending delete status=%d", deleted.Code)
	}
	// Wrong verification codes consume an attempt, and the real code cannot bypass the limit.
	email := "test@example.com"
	if _, e = db.ExecContext(ctx, `INSERT INTO email_codes(email,code_hash,expires_at) VALUES(?,?,UTC_TIMESTAMP(6)+INTERVAL 10 MINUTE)`, email, hash(email+":123456")); e != nil {
		t.Fatal(e)
	}
	for i := 0; i < 6; i++ {
		code := "000000"
		if i == 5 {
			code = "123456"
		}
		r = httptest.NewRequest("POST", "/", strings.NewReader(`{"email":"test@example.com","code":"`+code+`"}`))
		w = httptest.NewRecorder()
		a.verifyCode(w, r)
		if w.Code != 401 {
			t.Fatalf("attempt limit %d: %d", i, w.Code)
		}
	}

}
