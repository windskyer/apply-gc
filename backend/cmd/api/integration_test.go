package main

import (
	"apply-gc/migrations"
	"context"
	"crypto/aes"
	"crypto/cipher"
	"database/sql"
	"encoding/json"
	"fmt"
	"github.com/go-sql-driver/mysql"
	"io"
	"net/http"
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
	t.Run("support", func(t *testing.T) { checkSupport(t, db) })
	b, _ := aes.NewCipher(make([]byte, 32))
	box, _ := cipher.NewGCM(b)
	a := &app{db: db, box: box}
	if _, e = db.ExecContext(ctx, `INSERT INTO products(id,name,face_usd,price_cents,active,payment_qr) VALUES('us25','Apple US $25',25,19000,true,'/qr/us25.png')`); e != nil {
		t.Fatal(e)
	}
	if _, e = db.ExecContext(ctx, `INSERT INTO gift_cards(product_id,ciphertext,fingerprint) VALUES('us25',?,?)`, a.encrypt("TEST-CARD"), hash("TEST-CARD")); e != nil {
		t.Fatal(e)
	}
	if _, e = db.ExecContext(ctx, `INSERT INTO products(id,name,face_usd,price_cents,active,payment_qr) VALUES('offline','Offline card',50,35000,false,'')`); e != nil {
		t.Fatal(e)
	}
	checkInventory := func(available, reserved, delivered int64) {
		t.Helper()
		result := httptest.NewRecorder()
		a.adminProducts(result, httptest.NewRequest("GET", "/api/admin/products", nil))
		if result.Code != 200 {
			t.Fatalf("inventory response: %s", result.Body.String())
		}
		var products []adminProduct
		if err := json.Unmarshal(result.Body.Bytes(), &products); err != nil {
			t.Fatal(err)
		}
		if len(products) != 2 {
			t.Fatalf("expected active and inactive products: %d", len(products))
		}
		var found bool
		for _, p := range products {
			if p.ID == "us25" {
				found = true
				if p.Stock != available || p.Reserved != reserved || p.Delivered != delivered || p.Total != available+reserved+delivered {
					t.Fatalf("incorrect inventory: %+v", p)
				}
			}
			if p.ID == "offline" && (p.Active || p.Total != 0) {
				t.Fatalf("incorrect inactive product: %+v", p)
			}
		}
		if !found || strings.Contains(result.Body.String(), "TEST-CARD") || strings.Contains(result.Body.String(), "ciphertext") {
			t.Fatal("inventory missing product or leaked card")
		}
	}
	listCards := func(product string) []cardSummary {
		t.Helper()
		w := httptest.NewRecorder()
		a.adminCards(w, httptest.NewRequest("GET", "/api/admin/cards?page=1&product_id="+product, nil))
		var page struct{ Cards []cardSummary }
		if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &page) != nil || strings.Contains(w.Body.String(), "TEST-CARD") {
			t.Fatal("invalid card listing")
		}
		return page.Cards
	}
	cardAction := func(handler http.HandlerFunc, id, product string, want int) string {
		t.Helper()
		r := httptest.NewRequest("POST", "/api/admin/cards/", strings.NewReader(`{"product_id":"`+product+`"}`))
		r.SetPathValue("id", id)
		w := httptest.NewRecorder()
		handler(w, r)
		if w.Code != want {
			t.Fatalf("card action status %d, want %d", w.Code, want)
		}
		return w.Body.String()
	}
	if _, e = db.ExecContext(ctx, "INSERT INTO gift_cards(product_id,ciphertext,fingerprint) VALUES('offline',?,?)", a.encrypt("DELETE-ME"), hash("DELETE-ME")); e != nil {
		t.Fatal(e)
	}
	extra := listCards("offline")[0]
	cardAction(a.deleteCard, extra.ID, "us25", 409)
	cardAction(a.deleteCard, extra.ID, "offline", 200)
	cardAction(a.deleteCard, extra.ID, "offline", 409)
	firstCard := listCards("us25")[0]
	if firstCard.Status != "available" || !strings.Contains(cardAction(a.revealCard, firstCard.ID, "us25", 200), "TEST-CARD") {
		t.Fatal("card lookup failed")
	}
	checkInventory(1, 0, 0)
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
	cardAction(a.deleteCard, firstCard.ID, "us25", 409)
	checkInventory(0, 1, 0)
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
	oldTelegramClient := telegramClient
	t.Cleanup(func() { telegramClient = oldTelegramClient })
	a.bot, a.chat = "test-token", "-123"
	a.admins = map[int64]bool{42: true}
	sent, edited := 0, 0
	failFirstEdit := true
	telegramClient = &http.Client{Transport: mailTransport(func(req *http.Request) (*http.Response, error) {
		var payload map[string]any
		if strings.HasSuffix(req.URL.Path, "/sendPhoto") {
			if err := req.ParseMultipartForm(1 << 20); err != nil {
				t.Fatal(err)
			}
			if len(req.MultipartForm.File["photo"]) != 1 || !strings.Contains(req.FormValue("reply_markup"), "gc:confirm:") {
				t.Fatal("missing photo or keyboard")
			}
			payload = map[string]any{"text": req.FormValue("caption")}
		} else if err := json.NewDecoder(req.Body).Decode(&payload); err != nil {
			t.Fatal(err)
		}
		switch {
		case strings.HasSuffix(req.URL.Path, "/sendPhoto"):
			sent++
			if !strings.Contains(payload["text"].(string), order["id"]) {
				t.Fatal("wrong notification order")
			}
			return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(fmt.Sprintf(`{"ok":true,"result":{"message_id":%d}}`, sent)))}, nil
		case strings.HasSuffix(req.URL.Path, "/editMessageCaption"):
			if failFirstEdit {
				failFirstEdit = false
				return &http.Response{StatusCode: 503, Body: io.NopCloser(strings.NewReader(`{"ok":false,"error_code":503}`))}, nil
			}
			if payload["parse_mode"] != "HTML" || !strings.Contains(payload["caption"].(string), "管理后台") {
				t.Fatal("message edit missing HTML mode")
			}
			edited++
			if !strings.Contains(payload["caption"].(string), "已确认收款") || strings.Contains(payload["caption"].(string), "TEST-CARD") {
				t.Fatal("incorrect confirmation message")
			}
			keyboard := payload["reply_markup"].(map[string]any)["inline_keyboard"].([]any)
			if len(keyboard) != 0 {
				t.Fatal("review buttons not removed")
			}
		case strings.HasSuffix(req.URL.Path, "/answerCallbackQuery"):
		default:
			t.Fatalf("unexpected Telegram call %s", req.URL.Path)
		}
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(`{"ok":true,"result":true}`)), Header: make(http.Header)}, nil
	})}
	a.sendJob(ctx)
	a.sendJob(ctx)
	if sent != 1 {
		t.Fatalf("notification sent %d times", sent)
	}
	for i, shift := range []int{6, 10} {
		if _, err := db.ExecContext(ctx, `UPDATE orders SET review_started_at=TIMESTAMPADD(MINUTE,?,review_started_at) WHERE id=?`, -shift, order["id"]); err != nil {
			t.Fatal(err)
		}
		if _, err := db.ExecContext(ctx, `UPDATE jobs SET next_at=TIMESTAMPADD(MINUTE,?,next_at) WHERE order_id=?`, -shift, order["id"]); err != nil {
			t.Fatal(err)
		}
		a.sendJob(ctx)
		a.sendJob(ctx)
		if sent != i+2 {
			t.Fatalf("reminder %d: total messages=%d", i+1, sent)
		}
	}
	adminResult := httptest.NewRecorder()
	a.reviewHTTP(adminResult, httptest.NewRequest("POST", "/", strings.NewReader(fmt.Sprintf(`{"order_id":"%s","action":"confirm","actor":42}`, order["id"]))))
	if adminResult.Code != 200 {
		t.Fatal(adminResult.Body.String())
	}
	if !a.syncNext(ctx) {
		t.Fatal("missing first edit")
	}
	var retries int
	if err := db.QueryRowContext(ctx, `SELECT COUNT(*) FROM telegram_messages WHERE order_id=? AND next_at>UTC_TIMESTAMP(6)`, order["id"]).Scan(&retries); err != nil || retries != 1 {
		t.Fatal("failed edit not scheduled", err)
	}
	if _, err := db.ExecContext(ctx, `UPDATE telegram_messages SET next_at=UTC_TIMESTAMP(6) WHERE order_id=? AND next_at>UTC_TIMESTAMP(6)`, order["id"]); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 3; i++ {
		if !a.syncNext(ctx) {
			t.Fatal("missing payment edit", i)
		}
	}
	if edited != 3 || a.syncNext(ctx) {
		t.Fatal("expected original and both reminders to be edited")
	}
	var callback telegramCallback
	callback.ID = "test-callback"
	callback.From.ID = 42
	callback.Message.Chat.ID = -123
	callback.Message.ID = 99
	callback.Message.Photo = []json.RawMessage{json.RawMessage("{}")}
	callback.Data = "gc:confirm:" + order["id"]
	a.handleTelegramCallback(ctx, callback)
	a.handleTelegramCallback(ctx, callback)
	if !a.syncNext(ctx) || edited != 4 || a.syncNext(ctx) {
		t.Fatalf("message updates=%d", edited)
	}
	if err := a.review(ctx, review{OrderID: order["id"], Action: "reject", Actor: 42}); err == nil {
		t.Fatal("opposite duplicate review accepted")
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
	cardAction(a.deleteCard, firstCard.ID, "us25", 409)
	checkInventory(0, 0, 1)
	// Confirming payment must queue and email the assigned card, with retry and resend.
	t.Setenv("RESEND_API_KEY", "test-key")
	t.Setenv("RESEND_FROM_EMAIL", "GC <noreply@example.com>")
	oldMailClient := mailClient
	t.Cleanup(func() { mailClient = oldMailClient })
	mailStatus := 500
	mailClient = &http.Client{Transport: mailTransport(func(req *http.Request) (*http.Response, error) {
		var payload struct {
			To   []string
			Text string
			HTML string
		}
		if err := json.NewDecoder(req.Body).Decode(&payload); err != nil {
			t.Fatal(err)
		}
		if len(payload.To) != 1 || payload.To[0] != "test@example.com" || !strings.Contains(payload.Text, "TEST-CARD") || !strings.Contains(payload.Text, order["id"]) {
			t.Fatal("incorrect gift card mail")
		}
		return &http.Response{StatusCode: mailStatus, Body: io.NopCloser(strings.NewReader(`{}`)), Header: make(http.Header)}, nil
	})}
	a.sendMailJob(ctx)
	var done bool
	var attempts int
	if e = db.QueryRowContext(ctx, `SELECT done,attempts FROM jobs WHERE order_id=? AND kind='mail'`, order["id"]).Scan(&done, &attempts); e != nil || done || attempts != 1 {
		t.Fatalf("mail retry: done=%v attempts=%d err=%v", done, attempts, e)
	}
	resend := httptest.NewRequest("POST", "/", nil)
	resend.SetPathValue("id", order["id"])
	queued := httptest.NewRecorder()
	a.resendOrderMail(queued, resend)
	if queued.Code != 202 {
		t.Fatalf("mail requeue: %d %s", queued.Code, queued.Body.String())
	}
	mailStatus = 200
	a.sendMailJob(ctx)
	if e = db.QueryRowContext(ctx, `SELECT done FROM jobs WHERE order_id=? AND kind='mail'`, order["id"]).Scan(&done); e != nil || !done {
		t.Fatalf("mail not marked sent: %v", e)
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
	history := httptest.NewRecorder()
	a.adminOrders(history, httptest.NewRequest("GET", "/api/admin/orders?include_archived=1", nil))
	var entries []struct {
		ID       string
		Archived bool
	}
	if history.Code != 200 || json.Unmarshal(history.Body.Bytes(), &entries) != nil || len(entries) != 1 || entries[0].ID != order["id"] || !entries[0].Archived {
		t.Fatal("archived order missing from history")
	}
	r.Header.Set("Authorization", "Bearer invalid")
	w = httptest.NewRecorder()
	a.order(w, r)
	if w.Code != 404 {
		t.Fatal("unauthorized card disclosure")
	}
	deliveredID := order["id"]
	request := refundChange{"pending", "购买有误"}
	if err := a.changeRefund(ctx, deliveredID, request, hash(order["access_token"]), 0); err != verifyRefund {
		t.Fatalf("unverified refund: %v", err)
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
	r = httptest.NewRequest("POST", "/", nil)
	r.SetPathValue("id", pending["id"])
	r.Header.Set("Authorization", "Bearer "+pending["access_token"])
	w = httptest.NewRecorder()
	a.notice(w, r)
	if w.Code != 200 {
		t.Fatal(w.Body.String())
	}
	if _, e = db.ExecContext(ctx, `UPDATE orders SET expires_at=UTC_TIMESTAMP(6)-INTERVAL 25 HOUR WHERE id=?`, pending["id"]); e != nil {
		t.Fatal(e)
	}
	a.expireOrders(ctx)
	w = create()
	if w.Code != 201 {
		t.Fatalf("stale review did not release inventory: %s", w.Body.String())
	}
	late := review{OrderID: pending["id"], Action: "confirm", Actor: 1}
	if e = a.review(ctx, late); e == nil {
		t.Fatal("confirmed without inventory")
	}
	var replacement map[string]string
	if e = json.Unmarshal(w.Body.Bytes(), &replacement); e != nil {
		t.Fatal(e)
	}
	if _, e = db.ExecContext(ctx, `UPDATE orders SET expires_at=UTC_TIMESTAMP(6)-INTERVAL 1 MINUTE WHERE id=?`, replacement["id"]); e != nil {
		t.Fatal(e)
	}
	a.expireOrders(ctx)
	if e = a.review(ctx, late); e != nil {
		t.Fatal(e)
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

	// A valid token for one order cannot read another customer's order.
	if _, e = db.ExecContext(ctx, `INSERT INTO orders(id,email,token_hash,product_id,quantity,amount_cents,payment_qr,expires_at) VALUES('OTHER1','other@example.com',?,'us25',1,19000,'/qr/us25.png',UTC_TIMESTAMP(6)+INTERVAL 30 MINUTE)`, hash("other-private-token")); e != nil {
		t.Fatal(e)
	}
	for _, token := range []string{"", order["access_token"]} {
		request := httptest.NewRequest("GET", "/api/orders/OTHER1", nil)
		request.SetPathValue("id", "OTHER1")
		if token != "" {
			request.Header.Set("Authorization", "Bearer "+token)
		}
		result := httptest.NewRecorder()
		a.order(result, request)
		if result.Code != 404 || strings.Contains(result.Body.String(), "other@example.com") {
			t.Fatal("cross-customer order access")
		}
	}
	// Successful email verification returns only that email's orders.
	if _, e = db.ExecContext(ctx, `UPDATE email_codes SET attempts=0,code_hash=?,expires_at=UTC_TIMESTAMP(6)+INTERVAL 10 MINUTE WHERE email=?`, hash(email+":123456"), email); e != nil {
		t.Fatal(e)
	}
	verified := httptest.NewRecorder()
	a.verifyCode(verified, httptest.NewRequest("POST", "/", strings.NewReader(`{"email":"test@example.com","code":"123456"}`)))
	if verified.Code != 200 {
		t.Fatalf("email verification: %d %s", verified.Code, verified.Body.String())
	}
	var accesses []map[string]string
	if e = json.Unmarshal(verified.Body.Bytes(), &accesses); e != nil {
		t.Fatal(e)
	}
	if len(accesses) == 0 {
		t.Fatal("own orders missing")
	}
	for _, access := range accesses {
		var owner string
		if e = db.QueryRowContext(ctx, `SELECT email FROM orders WHERE id=?`, access["id"]).Scan(&owner); e != nil || owner != email {
			t.Fatal("verification returned another customer's order")
		}
	}

	var verifiedToken string
	for _, access := range accesses {
		if access["id"] == deliveredID {
			verifiedToken = access["access_token"]
		}
	}
	if err := a.changeRefund(ctx, deliveredID, request, hash(verifiedToken), 0); err != nil {
		t.Fatal(err)
	}
	if err := a.changeRefund(ctx, deliveredID, request, hash(verifiedToken), 0); err != invalidRefund {
		t.Fatalf("duplicate refund: %v", err)
	}
	if err := a.review(ctx, review{OrderID: deliveredID, Action: "confirm", Actor: 1}); err == nil {
		t.Fatal("refund did not block payment review")
	}
	for _, step := range []refundChange{{"approved", ""}, {"refunded", "WX123456"}} {
		if err := a.changeRefund(ctx, deliveredID, step, "", 1); err != nil {
			t.Fatal(err)
		}
	}
	if err := db.QueryRowContext(ctx, `SELECT COUNT(*) FROM gift_cards WHERE order_id=?`, deliveredID).Scan(&count); err != nil || count != 1 {
		t.Fatal("refunded card was recycled", err)
	}
	r = httptest.NewRequest("GET", "/", nil)
	r.SetPathValue("id", deliveredID)
	r.Header.Set("Authorization", "Bearer "+verifiedToken)
	w = httptest.NewRecorder()
	a.order(w, r)
	if w.Code != 200 || strings.Contains(w.Body.String(), "TEST-CARD") || !strings.Contains(w.Body.String(), `"refund_status":"refunded"`) {
		t.Fatal("unsafe refund response", w.Body.String())
	}
}
