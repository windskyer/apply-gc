package main

import (
	"apply-gc/internal/logging"
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/rand"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"math/big"
	"net/http"
	"net/mail"
	"strings"
	"time"
)

var mailClient = &http.Client{Timeout: 20 * time.Second}

func mailConfigured() bool {
	return env("RESEND_API_KEY") != "" && env("RESEND_FROM_EMAIL") != ""
}

func sendMail(ctx context.Context, to, subject, body string, htmlBody ...string) error {
	if !mailConfigured() {
		return errors.New("Resend not configured")
	}
	from := env("RESEND_FROM_EMAIL")
	for _, value := range []string{to, from, subject} {
		if strings.ContainsAny(value, "\r\n") {
			return errors.New("invalid email header")
		}
	}
	if _, err := mail.ParseAddress(from); err != nil {
		return errors.New("invalid RESEND_FROM_EMAIL address")
	}
	message := map[string]any{"from": from, "to": []string{to}, "subject": subject, "text": body}
	if len(htmlBody) > 0 && htmlBody[0] != "" {
		message["html"] = htmlBody[0]
		if strings.Contains(htmlBody[0], "cid:gc-banner") {
			message["attachments"] = []map[string]any{{"filename": "gc-banner.png", "content_id": "gc-banner", "content": telegramBanner}}
		}
	}
	payload, err := json.Marshal(message)
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, "https://api.resend.com/emails", bytes.NewReader(payload))
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+env("RESEND_API_KEY"))
	req.Header.Set("Content-Type", "application/json")
	resp, err := mailClient.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		var provider struct {
			Name    string `json:"name"`
			Message string `json:"message"`
		}
		decodeErr := json.NewDecoder(io.LimitReader(resp.Body, 16<<10)).Decode(&provider)
		// Only approved error fields are retained; never log the raw response or payload.
		clean := func(value string) string {
			for _, secret := range append(append([]string{env("RESEND_API_KEY"), to, from, subject, body}, htmlBody...), strings.Split(body, "\n")...) {
				if secret != "" {
					value = strings.ReplaceAll(value, secret, "[REDACTED]")
				}
			}
			value = logging.SafeText(value)
			if len(value) > 1024 {
				value = value[:1024] + "…"
			}
			return value
		}
		detail := fmt.Sprintf("Resend send failed: HTTP %d", resp.StatusCode)
		if decodeErr != nil {
			detail += " response=invalid_json"
		} else {
			detail += fmt.Sprintf(" type=%q message=%q", clean(provider.Name), clean(provider.Message))
		}
		if id := resp.Header.Get("x-request-id"); id != "" {
			detail += fmt.Sprintf(" provider_request_id=%q", clean(id))
		}
		if id := resp.Header.Get("cf-ray"); id != "" {
			detail += fmt.Sprintf(" cf_ray=%q", clean(id))
		}
		switch resp.StatusCode {
		case 401:
			detail += " hint=check_RESEND_API_KEY_and_recreate_container"
		case 403:
			detail += " hint=check_key_permissions_and_verified_sender_domain"
		case 429:
			detail += " hint=rate_limited"
		}
		if retry := resp.Header.Get("Retry-After"); retry != "" {
			detail += fmt.Sprintf(" retry_after=%q", clean(retry))
		}
		return errors.New(detail)
	}
	return nil
}
func (a *app) sendCode(w http.ResponseWriter, r *http.Request) {
	if !mailConfigured() {
		fail(w, 503, "邮件服务尚未配置，请联系商家")
		return
	}
	var v struct {
		Email string `json:"email"`
	}
	if !decode(w, r, &v) {
		return
	}
	addr, e := mail.ParseAddress(v.Email)
	if e != nil || addr.Address != v.Email {
		fail(w, 400, "邮箱无效")
		return
	}
	n, e := rand.Int(rand.Reader, big.NewInt(1000000))
	if e != nil {
		logging.From(r.Context()).Error("mail.operation_failed", "error", e)
		fail(w, 500, "生成失败")
		return
	}
	code := fmt.Sprintf("%06d", n.Int64())
	ctx := r.Context()
	tx, e := a.db.BeginTx(ctx, nil)
	if e != nil {
		logging.From(r.Context()).Error("mail.operation_failed", "error", e)
		fail(w, 500, "提交失败")
		return
	}
	defer tx.Rollback()
	_, e = tx.ExecContext(ctx, `INSERT INTO email_codes(email,code_hash,expires_at,sent_at) VALUES(?,'',UTC_TIMESTAMP(6),'1970-01-01 00:00:01') ON DUPLICATE KEY UPDATE email=email`, v.Email)
	if e != nil {
		logging.From(r.Context()).Error("mail.operation_failed", "error", e)
		fail(w, 500, "提交失败")
		return
	}
	var sent time.Time
	if e = tx.QueryRowContext(ctx, `SELECT sent_at FROM email_codes WHERE email=? FOR UPDATE`, v.Email).Scan(&sent); e != nil {
		logging.From(r.Context()).Error("mail.operation_failed", "error", e)
		fail(w, 500, "提交失败")
		return
	}
	if time.Since(sent) < time.Minute {
		fail(w, 429, "请一分钟后再试")
		return
	}
	_, e = tx.ExecContext(ctx, `UPDATE email_codes SET code_hash=?,attempts=0,expires_at=UTC_TIMESTAMP(6)+INTERVAL 10 MINUTE,sent_at=UTC_TIMESTAMP(6) WHERE email=?`, hash(v.Email+":"+code), v.Email)
	if e != nil {
		logging.From(r.Context()).Error("mail.operation_failed", "error", e)
		fail(w, 500, "提交失败")
		return
	}
	if e = tx.Commit(); e != nil {
		logging.From(r.Context()).Error("mail.operation_failed", "error", e)
		fail(w, 500, "提交失败")
		return
	}
	text, html, e := renderVerificationMail(code)
	if e != nil {
		logging.From(ctx).Error("mail.render_failed", "kind", "verification", "error", e)
		fail(w, 500, "邮件生成失败")
		return
	}
	if e = sendMail(ctx, v.Email, "GC · 订单查询验证码", text, html); e != nil {
		logging.From(r.Context()).Error("mail.operation_failed", "error", e)
		fail(w, 502, "邮件发送失败，请稍后再试")
		return
	}
	reply(w, 200, map[string]bool{"ok": true})
}
func (a *app) verifyCode(w http.ResponseWriter, r *http.Request) {
	var v struct {
		Email string `json:"email"`
		Code  string `json:"code"`
	}
	if !decode(w, r, &v) {
		return
	}
	ctx := r.Context()
	tx, e := a.db.BeginTx(ctx, nil)
	if e != nil {
		logging.From(r.Context()).Error("mail.operation_failed", "error", e)
		fail(w, 500, "验证失败")
		return
	}
	defer tx.Rollback()
	var stored string
	e = tx.QueryRowContext(ctx, `SELECT code_hash FROM email_codes WHERE email=? AND expires_at>UTC_TIMESTAMP(6) AND attempts<5 FOR UPDATE`, v.Email).Scan(&stored)
	if e != nil {
		if !errors.Is(e, sql.ErrNoRows) {
			logging.From(ctx).Error("mail.verify_failed", "stage", "read_code", "error", e)
		}
		fail(w, 401, "验证码无效或已过期")
		return
	}
	if _, e = tx.ExecContext(ctx, `UPDATE email_codes SET attempts=attempts+1 WHERE email=?`, v.Email); e != nil {
		logging.From(r.Context()).Error("mail.operation_failed", "error", e)
		fail(w, 500, "验证失败")
		return
	}
	if !hmac.Equal([]byte(stored), []byte(hash(v.Email+":"+v.Code))) {
		tx.Commit()
		fail(w, 401, "验证码无效或已过期")
		return
	}
	rows, e := tx.QueryContext(ctx, `SELECT id FROM orders WHERE email=? ORDER BY created_at DESC,id DESC LIMIT 100 FOR UPDATE`, v.Email)
	if e != nil {
		logging.From(r.Context()).Error("mail.operation_failed", "error", e)
		fail(w, 500, "查询失败")
		return
	}
	ids := []string{}
	for rows.Next() {
		var id string
		if e = rows.Scan(&id); e != nil {
			rows.Close()
			logging.From(r.Context()).Error("mail.operation_failed", "error", e)
			fail(w, 500, "查询失败")
			return
		}
		ids = append(ids, id)
	}
	e = rows.Err()
	rows.Close()
	if e != nil {
		logging.From(r.Context()).Error("mail.operation_failed", "error", e)
		fail(w, 500, "查询失败")
		return
	}
	out := []map[string]string{}
	for _, id := range ids {
		token := random()
		if _, e = tx.ExecContext(ctx, `UPDATE orders SET verified_at=UTC_TIMESTAMP(6),token_hash=? WHERE id=?`, hash(token), id); e != nil {
			logging.From(r.Context()).Error("mail.operation_failed", "error", e)
			fail(w, 500, "查询失败")
			return
		}
		out = append(out, map[string]string{"id": id, "access_token": token})
	}
	if _, e = tx.ExecContext(ctx, `DELETE FROM email_codes WHERE email=?`, v.Email); e != nil {
		logging.From(r.Context()).Error("mail.operation_failed", "error", e)
		fail(w, 500, "验证失败")
		return
	}
	if e = tx.Commit(); e != nil {
		logging.From(r.Context()).Error("mail.operation_failed", "error", e)
		fail(w, 500, "验证失败")
		return
	}
	reply(w, 200, out)
}
func (a *app) sendMailJob(ctx context.Context) {
	if !mailConfigured() {
		return
	}
	tx, e := a.db.BeginTx(ctx, nil)
	if e != nil {
		slog.Error("mail_job.failed", "stage", "begin_transaction", "error", e)
		return
	}
	defer tx.Rollback()
	var jid int64
	var attempts int
	var id, email, product string
	var quantity int
	var amount int64
	e = tx.QueryRowContext(ctx, `SELECT j.id,o.id,o.email,j.attempts,p.name,o.quantity,o.amount_cents FROM jobs j JOIN orders o ON o.id=j.order_id JOIN products p ON p.id=o.product_id WHERE j.kind='mail' AND o.refund_status IN ('none','rejected') AND o.payment_status='confirmed' AND o.delivery_status='delivered' AND NOT j.done AND j.next_at<=now() ORDER BY j.id LIMIT 1 FOR UPDATE SKIP LOCKED`).Scan(&jid, &id, &email, &attempts, &product, &quantity, &amount)
	if errors.Is(e, sql.ErrNoRows) {
		return
	}
	if e != nil {
		slog.Error("mail_job.failed", "stage", "read_job", "error", e)
		return
	}
	rows, e := tx.QueryContext(ctx, `SELECT ciphertext FROM gift_cards WHERE order_id=? ORDER BY id`, id)
	if e != nil {
		slog.Error("mail_job.failed", "stage", "read_cards", "job_id", jid, "order_id", id, "error", e)
		return
	}
	codes := []string{}
	for rows.Next() {
		var c string
		if e = rows.Scan(&c); e != nil {
			rows.Close()
			slog.Error("mail_job.failed", "stage", "decode_cards", "job_id", jid, "order_id", id, "error", e)
			return
		}
		s, e := a.decrypt(c)
		if e != nil {
			rows.Close()
			slog.Error("mail_job.failed", "stage", "decode_cards", "job_id", jid, "order_id", id, "error", e)
			return
		}
		codes = append(codes, s)
	}
	e = rows.Err()
	rows.Close()
	if e != nil {
		slog.Error("mail_job.failed", "stage", "read_cards", "job_id", jid, "order_id", id, "error", e)
		return
	}
	if len(codes) == 0 {
		slog.Error("mail_job.failed", "stage", "read_cards", "order_id", id, "error", "no gift cards assigned")
		return
	}
	text, html, e := renderDeliveryMail(id, product, quantity, amount, codes)
	if e != nil {
		slog.Error("mail_job.failed", "stage", "render_template", "order_id", id, "error", e)
		return
	}
	e = sendMail(ctx, email, "您的 Apple 礼品卡已送达 · "+product, text, html)
	if e != nil {
		slog.Error("mail_job.failed", "stage", "send_mail", "job_id", jid, "order_id", id, "attempt", attempts+1, "retry_seconds", 300, "error", e)
	}
	_, err := tx.ExecContext(ctx, `UPDATE jobs SET done=?,attempts=attempts+1,next_at=now()+INTERVAL 5 MINUTE WHERE id=?`, e == nil, jid)
	if err != nil {
		slog.Error("mail_job.failed", "stage", "update_job", "job_id", jid, "error", err)
		return
	}
	if err = tx.Commit(); err != nil {
		slog.Error("mail_job.failed", "stage", "commit", "job_id", jid, "error", err)
		return
	}
	if e == nil {
		slog.Info("mail_job.sent", "job_id", jid, "order_id", id)
	}
}
