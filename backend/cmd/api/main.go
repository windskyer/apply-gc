package main

import (
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"

	"apply-gc/internal/database"
	"apply-gc/internal/logging"
	"apply-gc/migrations"
	"database/sql"
	"flag"
	"github.com/go-sql-driver/mysql"
	"io"
	"log/slog"
	"math/big"
	"net/http"
	"net/mail"
	"os"
	"os/signal"
	"regexp"
	"strconv"
	"strings"
	"syscall"
	"time"
	"unicode"
)

type app struct {
	support          map[int64]bool
	sessions         adminSessions
	db               *sql.DB
	box              cipher.AEAD
	admin, bot, chat string
	adminUsername    string
	admins           map[int64]bool
}

func env(k string) string { return strings.TrimSpace(os.Getenv(k)) }

func adminEmail() (string, error) {
	username := strings.ToLower(env("ADMIN_USERNAME"))
	if username == "" {
		return "suifeng10078@gmail.com", nil
	}
	addr, err := mail.ParseAddress(username)
	_, domain, _ := strings.Cut(username, "@")
	if err != nil || addr.Address != username || !strings.Contains(domain, ".") {
		return "", errors.New("ADMIN_USERNAME must be an email address")
	}
	return username, nil
}

// ADMIN_TOKEN remains a fallback for existing installations.
func adminPassword() (string, error) {
	if password := env("ADMIN_PASSWORD"); password != "" {
		if len([]rune(password)) < 8 {
			return "", errors.New("ADMIN_PASSWORD requires at least 8 characters")
		}
		return password, nil
	}
	if token := env("ADMIN_TOKEN"); len(token) >= 32 {
		return token, nil
	}
	return "", errors.New("set ADMIN_PASSWORD to at least 8 characters")
}
func random() string {
	b := make([]byte, 24)
	if _, e := rand.Read(b); e != nil {
		panic(e)
	}
	return hex.EncodeToString(b)
}

// Six uppercase letters/digits keep payment references easy to enter.
func newOrderID() (string, error) {
	const alphabet = "ABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789"
	var id [6]byte
	for i := range id {
		n, err := rand.Int(rand.Reader, big.NewInt(int64(len(alphabet))))
		if err != nil {
			return "", err
		}
		id[i] = alphabet[n.Int64()]
	}
	return string(id[:]), nil
}
func validOrderID(id string) bool {
	if len(id) == 6 {
		for _, c := range id {
			if !(c >= 'A' && c <= 'Z') && !(c >= '0' && c <= '9') {
				return false
			}
		}
		return true
	}

	return false
}
func hash(s string) string { h := sha256.Sum256([]byte(s)); return hex.EncodeToString(h[:]) }
func (a *app) encrypt(s string) string {
	n := make([]byte, a.box.NonceSize())
	if _, e := rand.Read(n); e != nil {
		panic(e)
	}
	return base64.StdEncoding.EncodeToString(a.box.Seal(n, n, []byte(s), nil))
}
func (a *app) decrypt(s string) (string, error) {
	b, e := base64.StdEncoding.DecodeString(s)
	if e != nil || len(b) < a.box.NonceSize() {
		return "", errors.New("invalid ciphertext")
	}
	p, e := a.box.Open(nil, b[:a.box.NonceSize()], b[a.box.NonceSize():], nil)
	return string(p), e
}
func reply(w http.ResponseWriter, n int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(n)
	json.NewEncoder(w).Encode(v)
}
func fail(w http.ResponseWriter, n int, s string) { reply(w, n, map[string]string{"error": s}) }
func decode(w http.ResponseWriter, r *http.Request, v any) bool {
	r.Body = http.MaxBytesReader(w, r.Body, 1<<20)
	d := json.NewDecoder(r.Body)
	d.DisallowUnknownFields()
	if e := d.Decode(v); e != nil {
		fail(w, 400, "请求格式错误")
		return false
	}
	if d.Decode(new(any)) != io.EOF {
		fail(w, 400, "请求格式错误")
		return false
	}
	return true
}
func (a *app) products(w http.ResponseWriter, r *http.Request) {
	rows, e := a.db.QueryContext(r.Context(), `SELECT p.id,p.name,p.face_usd,p.price_cents,p.payment_qr,(SELECT count(*) FROM gift_cards c WHERE c.product_id=p.id AND c.order_id IS NULL) FROM products p WHERE active ORDER BY face_usd`)
	if e != nil {
		logging.From(r.Context()).Error("products.failed", "error", e)
		fail(w, 500, "读取失败")
		return
	}
	defer rows.Close()
	out := []any{}
	for rows.Next() {
		var id, n, qr string
		var usd int
		var cents, stock int64
		if e = rows.Scan(&id, &n, &usd, &cents, &qr, &stock); e != nil {
			logging.From(r.Context()).Error("products.failed", "error", e)
			fail(w, 500, "读取失败")
			return
		}
		out = append(out, map[string]any{"id": id, "name": n, "face_usd": usd, "price_cents": cents, "stock": stock, "can_reserve": a.bot != "" && a.chat != "", "payment_qr": qr})
	}
	if e = rows.Err(); e != nil {
		logging.From(r.Context()).Error("products.failed", "error", e)
		fail(w, 500, "读取失败")
		return
	}
	reply(w, 200, out)
}
func (a *app) create(w http.ResponseWriter, r *http.Request) {
	var v struct {
		ProductID string `json:"product_id"`
		Email     string `json:"email"`
		Quantity  int    `json:"quantity"`
	}
	if !decode(w, r, &v) {
		return
	}
	addr, e := mail.ParseAddress(v.Email)
	if e != nil || addr.Address != v.Email || v.Quantity != 1 {
		fail(w, 400, "邮箱无效或购买数量不是 1 张")
		return
	}
	// Keep customer email, card contents and access tokens out of diagnostics.
	logFailure := func(stage string, err error) {
		logging.From(r.Context()).Error("order.create_failed", "stage", stage, "product_id", v.ProductID, "quantity", v.Quantity, "error", err)
	}
	ctx := r.Context()
	tx, e := a.db.BeginTx(ctx, nil)
	if e != nil {
		logFailure("begin_transaction", e)
		fail(w, 500, "创建失败")
		return
	}
	defer tx.Rollback()
	var price int64
	var qr string
	e = tx.QueryRowContext(ctx, `SELECT price_cents,payment_qr FROM products WHERE id=? AND active LOCK IN SHARE MODE`, v.ProductID).Scan(&price, &qr)
	if errors.Is(e, sql.ErrNoRows) {
		logFailure("product_unavailable", e)
		fail(w, 400, "商品不可购买")
		return
	}
	if e != nil {
		logFailure("read_product", e)
		fail(w, 500, "商品读取失败，请稍后重试")
		return
	}
	if qr == "" {
		logFailure("payment_qr_missing", errors.New("payment QR is not configured"))
		fail(w, 409, "商品尚未配置收款码，请联系商家")
		return
	}
	rows, e := tx.QueryContext(ctx, `SELECT id FROM gift_cards WHERE product_id=? AND order_id IS NULL ORDER BY id LIMIT ? FOR UPDATE SKIP LOCKED`, v.ProductID, v.Quantity)
	if e != nil {
		logFailure("read_inventory", e)
		fail(w, 500, "库存读取失败")
		return
	}
	ids := []int64{}
	for rows.Next() {
		var id int64
		if e = rows.Scan(&id); e != nil {
			rows.Close()
			logFailure("read_inventory", e)
			fail(w, 500, "库存读取失败")
			return
		}
		ids = append(ids, id)
	}
	e = rows.Err()
	rows.Close()
	if e != nil {
		logFailure("read_inventory", e)
		fail(w, 500, "库存读取失败")
		return
	}
	if len(ids) != v.Quantity {
		logFailure("insufficient_stock", fmt.Errorf("available=%d requested=%d", len(ids), v.Quantity))
		fail(w, 409, "库存不足")
		return
	}
	var id string
	token := random()
	stage := "insert_order"
	// The primary key enforces uniqueness; retry a random-number collision.
	for attempt := 0; attempt < 5; attempt++ {
		id, e = newOrderID()
		if e != nil {
			break
		}
		_, e = tx.ExecContext(ctx, `INSERT INTO orders(id,email,token_hash,product_id,quantity,amount_cents,payment_qr,expires_at) VALUES(?,?,?,?,?,?,?,UTC_TIMESTAMP(6)+INTERVAL 30 MINUTE)`, id, v.Email, hash(token), v.ProductID, v.Quantity, price*int64(v.Quantity), qr)
		var duplicate *mysql.MySQLError
		if !errors.As(e, &duplicate) || duplicate.Number != 1062 {
			break
		}
	}
	if e == nil {
		stage = "reserve_inventory"
		for _, cardID := range ids {
			if _, e = tx.ExecContext(ctx, `UPDATE gift_cards SET order_id=?,reserved_until=UTC_TIMESTAMP(6)+INTERVAL 30 MINUTE WHERE id=?`, id, cardID); e != nil {
				break
			}
		}
	}

	if e == nil {
		stage = "commit"
		e = tx.Commit()
	}
	if e != nil {
		logFailure(stage, e)
		fail(w, 500, "创建失败")
		return
	}
	logging.From(ctx).Info("order.created", "order_id", id, "product_id", v.ProductID, "amount_cents", price)
	reply(w, 201, map[string]string{"id": id, "access_token": token})
}
func (a *app) authorized(r *http.Request) bool {
	var h string
	e := a.db.QueryRowContext(r.Context(), `SELECT token_hash FROM orders WHERE id=?`, r.PathValue("id")).Scan(&h)
	if e != nil && !errors.Is(e, sql.ErrNoRows) {
		logging.From(r.Context()).Error("order.authorize_failed", "order_id", r.PathValue("id"), "error", e)
	}
	return e == nil && hmac.Equal([]byte(h), []byte(hash(strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer "))))
}
func (a *app) order(w http.ResponseWriter, r *http.Request) {
	if !a.authorized(r) {
		fail(w, 404, "订单不存在或访问凭证无效")
		return
	}
	var email, payment, delivery, name, qr, refund, decision string
	var amount int64
	var q int
	var expiry time.Time
	var reviewStarted *time.Time
	e := a.db.QueryRowContext(r.Context(), `SELECT o.email,o.payment_status,o.delivery_status,o.amount_cents,o.quantity,o.expires_at,o.review_started_at,p.name,o.payment_qr,o.refund_status,COALESCE((SELECT decision FROM refunds WHERE order_id=o.id),'') FROM orders o JOIN products p ON p.id=o.product_id WHERE o.id=?`, r.PathValue("id")).Scan(&email, &payment, &delivery, &amount, &q, &expiry, &reviewStarted, &name, &qr, &refund, &decision)
	if e != nil {
		logging.From(r.Context()).Error("order.failed", "error", e)
		fail(w, 500, "读取失败")
		return
	}
	cards := []string{}
	if delivery == "delivered" && !refundBlocked(refund) {
		rows, e := a.db.QueryContext(r.Context(), `SELECT ciphertext FROM gift_cards WHERE order_id=? ORDER BY id`, r.PathValue("id"))
		if e != nil {
			logging.From(r.Context()).Error("order.failed", "error", e)
			fail(w, 500, "读取失败")
			return
		}
		defer rows.Close()
		for rows.Next() {
			var c string
			rows.Scan(&c)
			s, e := a.decrypt(c)
			if e != nil {
				logging.From(r.Context()).Error("order.failed", "error", e)
				fail(w, 500, "卡密解密失败")
				return
			}
			cards = append(cards, s)
		}
	}
	reply(w, 200, map[string]any{"id": r.PathValue("id"), "email": email, "product": name, "quantity": q, "amount_cents": amount, "payment_status": payment, "delivery_status": delivery, "expires_at": expiry, "review_started_at": reviewStarted, "mail_enabled": mailConfigured(), "cards": cards, "payment_qr": qr, "refund_status": refund, "refund_decision": decision})
}
func (a *app) notice(w http.ResponseWriter, r *http.Request) {
	if !a.authorized(r) {
		fail(w, 404, "订单不存在或访问凭证无效")
		return
	}
	ctx := r.Context()
	tx, e := a.db.BeginTx(ctx, nil)
	if e != nil {
		logging.From(ctx).Error("payment_notice.failed", "order_id", r.PathValue("id"), "error", e)
		fail(w, 500, "提交失败")
		return
	}
	defer tx.Rollback()
	tag, e := tx.ExecContext(ctx, `UPDATE orders SET payment_status='review',review_started_at=UTC_TIMESTAMP(6) WHERE id=? AND payment_status='pending' AND expires_at>UTC_TIMESTAMP(6)`, r.PathValue("id"))
	if e == nil && affected(tag) > 0 {
		_, e = tx.ExecContext(ctx, `INSERT INTO jobs(order_id,kind,next_at)
			SELECT o.id,t.kind,TIMESTAMPADD(MINUTE,t.delay_minutes,o.review_started_at)
			FROM orders o CROSS JOIN (
				SELECT 'telegram' AS kind,0 AS delay_minutes
				UNION ALL SELECT 'telegram_5',5
				UNION ALL SELECT 'telegram_15',15
			) t WHERE o.id=?`, r.PathValue("id"))
	}
	if e == nil {
		e = tx.Commit()
	}
	if e != nil {
		logging.From(ctx).Error("payment_notice.failed", "order_id", r.PathValue("id"), "error", e)
		fail(w, 500, "提交失败")
		return
	}
	if affected(tag) == 0 {
		fail(w, 409, "订单已提交或已过期，请刷新查看")
		return
	}
	logging.From(ctx).Info("payment_notice.queued", "order_id", r.PathValue("id"))
	reply(w, 200, map[string]bool{"ok": true})
}

type review struct {
	OrderID string `json:"order_id"`
	Action  string `json:"action"`
	Actor   int64  `json:"actor"`
}

func (a *app) review(ctx context.Context, v review) (err error) {
	defer func() {
		logger := logging.From(ctx).With("order_id", v.OrderID, "action", v.Action, "actor", v.Actor)
		if err != nil {
			logger.Error("order.review_failed", "error", err)
		} else {
			logger.Info("order.review_completed")
		}
	}()
	if v.Action != "confirm" && v.Action != "reject" {
		return errors.New("无效操作")
	}
	tx, e := a.db.BeginTx(ctx, nil)
	if e != nil {
		return e
	}
	defer tx.Rollback()
	var status, product, refund string
	var quantity int
	e = tx.QueryRowContext(ctx, `SELECT payment_status,product_id,quantity,refund_status FROM orders WHERE id=? FOR UPDATE`, v.OrderID).Scan(&status, &product, &quantity, &refund)
	if e != nil {
		return e
	}
	if refundBlocked(refund) {
		return errors.New("订单已申请退款，无法审核收款")
	}
	if status == "confirmed" || status == "rejected" {
		if (status == "confirmed" && v.Action == "confirm") || (status == "rejected" && v.Action == "reject") {
			return nil
		}
		return errors.New("订单已处理，不能改为相反的审核结果")
	}
	if status != "review" {
		return errors.New("订单未处于待核实状态")
	}
	if v.Action == "confirm" {
		// A late confirmation may need fresh inventory after the hold expired.
		var held int
		if e = tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM gift_cards WHERE order_id=? AND product_id=?`, v.OrderID, product).Scan(&held); e != nil {
			return e
		}
		if held < quantity {
			result, err := tx.ExecContext(ctx, `UPDATE gift_cards SET order_id=?,reserved_until=NULL WHERE product_id=? AND order_id IS NULL ORDER BY id LIMIT ?`, v.OrderID, product, quantity-held)
			if err != nil {
				return err
			}
			if affected(result) != int64(quantity-held) {
				return errors.New("库存预留已到期，当前库存不足，请补货后重新确认")
			}
		}
		_, e = tx.ExecContext(ctx, `UPDATE orders SET payment_status='confirmed',delivery_status='delivered',reviewed_by=? WHERE id=?`, v.Actor, v.OrderID)
	} else {
		_, e = tx.ExecContext(ctx, `UPDATE orders SET payment_status='rejected',reviewed_by=? WHERE id=?`, v.Actor, v.OrderID)
		if e == nil {
			_, e = tx.ExecContext(ctx, `UPDATE gift_cards SET order_id=NULL,reserved_until=NULL WHERE order_id=?`, v.OrderID)
		}
	}
	if e != nil {
		return e
	}
	if v.Action == "confirm" {
		if _, e = tx.ExecContext(ctx, `INSERT INTO jobs(order_id,kind) VALUES(?,'mail') ON DUPLICATE KEY UPDATE order_id=order_id`, v.OrderID); e != nil {
			return e
		}
	}
	_, e = tx.ExecContext(ctx, `INSERT INTO audit_logs(order_id,action,actor) VALUES(?,?,?)`, v.OrderID, v.Action, v.Actor)
	if e != nil {
		return e
	}
	if e = queueEdits(ctx, tx, v.OrderID); e != nil {
		return e
	}
	return tx.Commit()
}
func (a *app) reviewHTTP(w http.ResponseWriter, r *http.Request) {
	var v review
	if !decode(w, r, &v) {
		return
	}
	v.Actor = 0
	if e := a.review(r.Context(), v); e != nil {
		fail(w, 409, e.Error())
		return
	}
	reply(w, 200, map[string]bool{"ok": true})
}

var giftCodePattern = regexp.MustCompile("^X[A-Z0-9]{15}$")

func normalizeGiftCodes(codes []string) error {
	seen := make(map[string]int, len(codes))
	for i, raw := range codes {
		code := strings.Map(func(r rune) rune {
			if unicode.IsSpace(r) {
				return -1
			}
			if r >= 'a' && r <= 'z' {
				return r - 'a' + 'A'
			}
			return r
		}, raw)
		if !giftCodePattern.MatchString(code) {
			return fmt.Errorf("第 %d 行格式错误，兑换码须以 X 开头，共 16 位英文字母或数字", i+1)
		}
		if first, exists := seen[code]; exists {
			return fmt.Errorf("第 %d 行与第 %d 行兑换码重复", i+1, first)
		}
		codes[i] = code
		seen[code] = i + 1
	}
	return nil
}

func (a *app) importCards(w http.ResponseWriter, r *http.Request) {
	var v struct {
		ProductID string   `json:"product_id"`
		Codes     []string `json:"codes"`
	}
	if !decode(w, r, &v) {
		return
	}
	if len(v.Codes) == 0 || len(v.Codes) > 1000 {
		fail(w, 400, "每次导入 1–1000 张")
		return
	}
	if err := normalizeGiftCodes(v.Codes); err != nil {
		fail(w, 400, err.Error())
		return
	}
	ctx := r.Context()
	tx, e := a.db.BeginTx(ctx, nil)
	if e != nil {
		logging.From(r.Context()).Error("importCards.failed", "error", e)
		fail(w, 500, "导入失败")
		return
	}
	defer tx.Rollback()
	for _, code := range v.Codes {
		_, e = tx.ExecContext(ctx, `INSERT INTO gift_cards(product_id,ciphertext,fingerprint) VALUES(?,?,?)`, v.ProductID, a.encrypt(code), hash(code))
		if e != nil {
			logging.From(ctx).Error("inventory.import_failed", "product_id", v.ProductID, "error", e)
			fail(w, 409, "商品不存在或卡密重复，整批未导入")
			return
		}
	}
	if e = tx.Commit(); e != nil {
		logging.From(r.Context()).Error("importCards.failed", "error", e)
		fail(w, 500, "导入失败")
		return
	}
	logging.From(ctx).Info("inventory.imported", "product_id", v.ProductID, "count", len(v.Codes))
	reply(w, 201, map[string]int{"imported": len(v.Codes)})
}
func (a *app) productAdmin(w http.ResponseWriter, r *http.Request) {
	var v struct {
		ID     string `json:"id"`
		Name   string `json:"name"`
		Face   int    `json:"face_usd"`
		Price  int64  `json:"price_cents"`
		Active bool   `json:"active"`
		QR     string `json:"payment_qr"`
	}
	if !decode(w, r, &v) {
		return
	}
	if !validPaymentQR(v.QR) || v.ID == "" || v.Name == "" || v.Face <= 0 || v.Price <= 0 || v.Price > 100000000 {
		fail(w, 400, "商品字段无效")
		return
	}
	_, e := a.db.ExecContext(r.Context(), `INSERT INTO products(id,name,face_usd,price_cents,active,payment_qr) VALUES(?,?,?,?,?,?) ON DUPLICATE KEY UPDATE name=?,face_usd=?,price_cents=?,active=?,payment_qr=?`, v.ID, v.Name, v.Face, v.Price, v.Active, v.QR, v.Name, v.Face, v.Price, v.Active, v.QR)
	if e != nil {
		logging.From(r.Context()).Error("productAdmin.failed", "error", e)
		fail(w, 500, "保存失败")
		return
	}
	reply(w, 200, map[string]bool{"ok": true})
}
func (a *app) adminOrders(w http.ResponseWriter, r *http.Request) {
	rows, e := a.db.QueryContext(r.Context(), `SELECT o.id,o.email,o.amount_cents,o.payment_status,o.delivery_status,o.created_at,
		CASE WHEN o.delivery_status='pending' AND o.payment_status IN ('pending','review')
			AND EXISTS (SELECT 1 FROM gift_cards c WHERE c.order_id=o.id)
			THEN IF(o.payment_status='review',o.expires_at+INTERVAL 24 HOUR,o.expires_at)
		END AS release_at,
		o.refund_status,o.archived_at IS NOT NULL,CASE WHEN o.payment_status<>'confirmed' THEN 'not_ready' WHEN j.id IS NULL THEN 'not_queued' WHEN j.done THEN 'sent' WHEN j.attempts>0 THEN 'retrying' ELSE 'queued' END FROM orders o LEFT JOIN jobs j ON j.order_id=o.id AND j.kind='mail' WHERE (? OR o.archived_at IS NULL) ORDER BY o.created_at DESC,o.id DESC LIMIT 200`, r.URL.Query().Get("include_archived") == "1")
	if e != nil {
		logging.From(r.Context()).Error("adminOrders.failed", "error", e)
		fail(w, 500, "读取失败")
		return
	}
	defer rows.Close()
	out := []any{}
	for rows.Next() {
		var archived bool
		var refund string
		var id, email, p, d, mailStatus string
		var amount int64
		var t time.Time
		var releaseAt *time.Time
		if e = rows.Scan(&id, &email, &amount, &p, &d, &t, &releaseAt, &refund, &archived, &mailStatus); e != nil {
			logging.From(r.Context()).Error("adminOrders.failed", "error", e)
			fail(w, 500, "读取失败")
			return
		}
		if p == "confirmed" && !mailConfigured() && mailStatus != "sent" {
			mailStatus = "unconfigured"
		}
		out = append(out, map[string]any{"id": id, "email": email, "amount_cents": amount, "payment_status": p, "delivery_status": d, "created_at": t, "release_at": releaseAt, "mail_status": mailStatus, "refund_status": refund, "archived": archived})
	}
	reply(w, 200, out)
}
func (a *app) worker(ctx context.Context) {
	tick := time.NewTicker(5 * time.Second)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
			a.sendRefundJob(ctx)
			a.sendJob(ctx)
			a.sendMailJob(ctx)
			a.expireOrders(ctx)
		}
	}
}
func (a *app) sendJob(ctx context.Context) {
	if a.bot == "" || a.chat == "" {
		return
	}
	tx, e := a.db.BeginTx(ctx, nil)
	if e != nil {
		slog.Error("telegram_notify.failed", "stage", "begin_transaction", "error", e)
		return
	}
	defer tx.Rollback()
	var jid, amount int64
	var id, email, name, kind string
	e = tx.QueryRowContext(ctx, `SELECT j.id,o.id,o.email,o.amount_cents,p.name,j.kind FROM jobs j JOIN orders o ON o.id=j.order_id JOIN products p ON p.id=o.product_id WHERE j.kind IN ('telegram','telegram_5','telegram_15') AND NOT j.done
		AND j.next_at<=UTC_TIMESTAMP(6) AND o.payment_status='review' AND o.refund_status IN ('none','rejected')
		AND (o.review_started_at IS NULL OR j.kind='telegram_15'
			OR UTC_TIMESTAMP(6)<TIMESTAMPADD(MINUTE,IF(j.kind='telegram',5,15),o.review_started_at))
		ORDER BY j.next_at,j.id LIMIT 1 FOR UPDATE SKIP LOCKED`).Scan(&jid, &id, &email, &amount, &name, &kind)
	if errors.Is(e, sql.ErrNoRows) {
		return
	}
	if e != nil {
		slog.Error("telegram_notify.failed", "stage", "read_job", "error", e)
		return
	}
	payload := telegramOrderPayload(a.chat, id, name, email, amount)
	if kind != "telegram" {
		minutes := "5"
		if kind == "telegram_15" {
			minutes = "15"
		}
		payload["text"] = "<b>⏰ 付款待核实已满 " + minutes + " 分钟，请尽快处理</b>\n" + payload["text"].(string)
	}
	var sent sentMessage
	err := a.sendCard(ctx, payload, &sent)
	if err == nil {
		err = sent.save(ctx, tx, a.chat, id, false)
	}
	ok := err == nil
	if err != nil {
		slog.Error("telegram_notify.failed", "stage", "send_message", "job_id", jid, "order_id", id, "retry_seconds", 60, "error", err)
	}
	_, e = tx.ExecContext(ctx, `UPDATE jobs SET done=?,attempts=attempts+1,next_at=UTC_TIMESTAMP(6)+INTERVAL 60 SECOND WHERE id=?`, ok, jid)
	if e != nil {
		slog.Error("telegram_notify.failed", "stage", "update_job", "job_id", jid, "order_id", id, "error", e)
		return
	}
	if e = tx.Commit(); e != nil {
		slog.Error("telegram_notify.failed", "stage", "commit", "job_id", jid, "order_id", id, "error", e)
		return
	}
	if ok {
		slog.Info("telegram_notify.sent", "job_id", jid, "order_id", id)
	}
}
func main() {
	logging.Setup()
	migrate := flag.Bool("migrate", false, "create MySQL tables and exit")
	healthcheck := flag.Bool("healthcheck", false, "probe the local HTTP health endpoint and exit")
	flag.Parse()
	if *healthcheck {
		if e := probeHealth(listenAddr()); e != nil {
			fatal("server.fatal", e)
		}
		return
	}
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()
	if *migrate {
		db, e := database.Open(ctx)
		if e != nil {
			fatal("server.fatal", e)
		}
		defer db.Close()
		if e = migrations.Apply(ctx, db); e != nil {
			fatal("server.fatal", e)
		}
		slog.Info("database.migrated")
		return
	}
	key, e := hex.DecodeString(env("CARD_ENCRYPTION_KEY"))
	if e != nil || len(key) != 32 {
		fatal("server.config_invalid", errors.New("CARD_ENCRYPTION_KEY must contain 64 hex characters"))
	}
	block, _ := aes.NewCipher(key)
	box, _ := cipher.NewGCM(block)
	username, e := adminEmail()
	if e != nil {
		fatal("server.config_invalid", e)
	}
	password, e := adminPassword()
	if e != nil {
		fatal("server.fatal", e)
	}
	db, e := database.Open(ctx)
	if e != nil {
		fatal("server.fatal", e)
	}
	defer db.Close()
	if e = db.PingContext(ctx); e != nil {
		fatal("server.fatal", e)
	}
	a := &app{db: db, box: box, admin: password, adminUsername: username, bot: env("TG_BOT_TOKEN"), chat: env("TG_CHAT_ID"), admins: map[int64]bool{}}
	for _, s := range strings.Split(env("TG_ADMIN_IDS"), ",") {
		id, e := strconv.ParseInt(strings.TrimSpace(s), 10, 64)
		if e == nil {
			a.admins[id] = true
		}
	}
	a.support = a.admins
	if ids := env("TG_SUPPORT_IDS"); ids != "" {
		a.support = map[int64]bool{}
		for _, raw := range strings.Split(ids, ",") {
			if id, err := strconv.ParseInt(strings.TrimSpace(raw), 10, 64); err == nil && id > 0 {
				a.support[id] = true
			}
		}
	}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/chat", a.supportChat)
	mux.HandleFunc("POST /api/chat", a.supportChat)
	mux.HandleFunc("GET /api/products", a.products)
	mux.HandleFunc("POST /api/order-access/send-code", a.sendCode)
	mux.HandleFunc("POST /api/order-access/verify", a.verifyCode)
	mux.HandleFunc("POST /api/restock", a.reserveRestock)
	mux.HandleFunc("POST /api/orders", a.create)
	mux.HandleFunc("GET /api/orders/{id}", a.order)
	mux.HandleFunc("POST /api/orders/{id}/paid-notice", a.notice)
	mux.HandleFunc("POST /api/orders/{id}/refund", a.requestRefund)
	mux.HandleFunc("GET /api/admin/refunds", a.adminOnly(a.adminRefunds))
	mux.HandleFunc("POST /api/admin/refunds/{id}", a.adminOnly(a.decideRefund))
	mux.HandleFunc("POST /api/admin/login", a.login)
	mux.HandleFunc("POST /api/admin/logout", a.logout)
	mux.HandleFunc("GET /api/admin/session", func(w http.ResponseWriter, r *http.Request) {
		reply(w, 200, map[string]bool{"authenticated": a.sessions.valid(r)})
	})
	mux.HandleFunc("GET /api/admin/products", a.adminOnly(a.adminProducts))
	mux.HandleFunc("POST /api/admin/products", a.adminOnly(a.productAdmin))
	mux.HandleFunc("GET /api/admin/cards", a.adminOnly(a.adminCards))
	mux.HandleFunc("POST /api/admin/cards/{id}/reveal", a.adminOnly(a.revealCard))
	mux.HandleFunc("POST /api/admin/cards/{id}/delete", a.adminOnly(a.deleteCard))
	mux.HandleFunc("POST /api/admin/cards", a.adminOnly(a.importCards))
	mux.HandleFunc("GET /api/admin/reservations", a.adminOnly(a.reservations))
	mux.HandleFunc("POST /api/admin/reservations/{id}", a.adminOnly(a.updateReservation))
	mux.HandleFunc("GET /api/admin/orders", a.adminOnly(a.adminOrders))
	mux.HandleFunc("POST /api/admin/orders/{id}/send-mail", a.adminOnly(a.resendOrderMail))
	mux.HandleFunc("POST /api/admin/orders/{id}/delete", a.adminOnly(a.deleteOrder))
	mux.HandleFunc("POST /api/admin/review", a.adminOnly(a.reviewHTTP))
	mux.HandleFunc("POST /api/admin/payment-qr", a.adminOnly(a.uploadPaymentQR))
	// Old static exports may still exist in web/ after an in-place upgrade.
	mux.HandleFunc("GET /admin", http.NotFound)
	mux.HandleFunc("GET /admin/", http.NotFound)
	mux.HandleFunc("GET /admin.html", http.NotFound)
	static := http.FileServer(http.Dir("../web"))
	mux.Handle("GET /qr/{file}", a.paymentQRImage(static))
	mux.Handle("/", static)
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, r *http.Request) {
		if err := a.db.PingContext(r.Context()); err != nil {
			logging.From(r.Context()).Error("database.health_failed", "error", err)
			fail(w, 503, "database unavailable")
			return
		}
		reply(w, 200, map[string]bool{"ok": true})
	})
	if a.bot == "" || a.chat == "" {
		slog.Warn("telegram_notify.disabled", "reason", "configure TG_BOT_TOKEN and TG_CHAT_ID")
	}
	if !mailConfigured() {
		slog.Warn("mail.disabled", "reason", "configure RESEND_API_KEY and RESEND_FROM_EMAIL")
	}
	go a.worker(ctx)
	go a.editWorker(ctx)
	if a.bot != "" && a.chat != "" {
		go restockWorker(ctx, "telegram", a.sendRestock)
	}
	if mailConfigured() {
		go restockWorker(ctx, "progress", a.sendProgress)
		go restockWorker(ctx, "email", a.sendRestockMail)
	}
	go a.telegramPoll(ctx)
	go a.expireSupport(ctx)
	limited := rateLimit(mux)
	srv := &http.Server{Addr: listenAddr(), Handler: requestLogging(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Referrer-Policy", "no-referrer")
		w.Header().Set("Cache-Control", "no-store")
		limited.ServeHTTP(w, r)
	})), ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 15 * time.Second, WriteTimeout: 20 * time.Second, IdleTimeout: 60 * time.Second}
	go func() {
		<-ctx.Done()
		c, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		if err := srv.Shutdown(c); err != nil {
			slog.Error("server.shutdown_failed", "error", err)
		} else {
			slog.Info("server.stopped")
		}
	}()
	slog.Info("server.started", "address", srv.Addr, "telegram_configured", a.bot != "" && a.chat != "", "mail_configured", mailConfigured())
	if e = srv.ListenAndServe(); e != nil && e != http.ErrServerClosed {
		fatal("server.fatal", e)
	}
}

func affected(r sql.Result) int64 {
	if r == nil {
		return 0
	}
	n, _ := r.RowsAffected()
	return n
}

func listenAddr() string {
	if addr := env("LISTEN_ADDR"); addr != "" {
		return addr
	}
	return "127.0.0.1:8080"
}
