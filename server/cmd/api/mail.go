package main

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/tls"
	"errors"
	"fmt"
	"math/big"
	"net"
	"net/http"
	"net/mail"
	"net/smtp"
	"strings"
	"time"
)

func sendMail(to, subject, body string) error {
	host, port, user, pass, from := env("SMTP_HOST"), env("SMTP_PORT"), env("SMTP_USER"), env("SMTP_PASSWORD"), env("SMTP_FROM")
	if host == "" || from == "" {
		return errors.New("SMTP not configured")
	}
	if port == "" {
		port = "587"
	}
	for _, s := range []string{to, from, subject} {
		if strings.ContainsAny(s, "\r\n") {
			return errors.New("invalid email header")
		}
	}
	sender, e := mail.ParseAddress(from)
	if e != nil {
		return errors.New("invalid SMTP_FROM address")
	}
	conn, e := net.DialTimeout("tcp", net.JoinHostPort(host, port), 10*time.Second)
	if e != nil {
		return e
	}
	defer conn.Close()
	conn.SetDeadline(time.Now().Add(20 * time.Second))
	c, e := smtp.NewClient(conn, host)
	if e != nil {
		return e
	}
	defer c.Close()
	if e = c.StartTLS(&tls.Config{ServerName: host, MinVersion: tls.VersionTLS12}); e != nil {
		return e
	}
	if user != "" {
		if e = c.Auth(smtp.PlainAuth("", user, pass, host)); e != nil {
			return e
		}
	}
	if e = c.Mail(sender.Address); e != nil {
		return e
	}
	if e = c.Rcpt(to); e != nil {
		return e
	}
	w, e := c.Data()
	if e != nil {
		return e
	}
	_, e = fmt.Fprintf(w, "From: %s\r\nTo: %s\r\nSubject: %s\r\nMIME-Version: 1.0\r\nContent-Type: text/plain; charset=UTF-8\r\n\r\n%s", from, to, subject, body)
	if e != nil {
		return e
	}
	if e = w.Close(); e != nil {
		return e
	}
	return c.Quit()
}
func (a *app) sendCode(w http.ResponseWriter, r *http.Request) {
	if env("SMTP_HOST") == "" {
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
		fail(w, 500, "生成失败")
		return
	}
	code := fmt.Sprintf("%06d", n.Int64())
	ctx := r.Context()
	tx, e := a.db.BeginTx(ctx, nil)
	if e != nil {
		fail(w, 500, "提交失败")
		return
	}
	defer tx.Rollback()
	_, e = tx.ExecContext(ctx, `INSERT INTO email_codes(email,code_hash,expires_at,sent_at) VALUES(?,'',UTC_TIMESTAMP(6),'1970-01-01 00:00:01') ON DUPLICATE KEY UPDATE email=email`, v.Email)
	if e != nil {
		fail(w, 500, "提交失败")
		return
	}
	var sent time.Time
	if e = tx.QueryRowContext(ctx, `SELECT sent_at FROM email_codes WHERE email=? FOR UPDATE`, v.Email).Scan(&sent); e != nil {
		fail(w, 500, "提交失败")
		return
	}
	if time.Since(sent) < time.Minute {
		fail(w, 429, "请一分钟后再试")
		return
	}
	_, e = tx.ExecContext(ctx, `UPDATE email_codes SET code_hash=?,attempts=0,expires_at=UTC_TIMESTAMP(6)+INTERVAL 10 MINUTE,sent_at=UTC_TIMESTAMP(6) WHERE email=?`, hash(v.Email+":"+code), v.Email)
	if e != nil {
		fail(w, 500, "提交失败")
		return
	}
	if e = tx.Commit(); e != nil {
		fail(w, 500, "提交失败")
		return
	}
	if e = sendMail(v.Email, "GC order verification code", "您的订单查询验证码："+code+"\n10 分钟有效。请勿向他人透露。"); e != nil {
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
		fail(w, 500, "验证失败")
		return
	}
	defer tx.Rollback()
	var stored string
	e = tx.QueryRowContext(ctx, `SELECT code_hash FROM email_codes WHERE email=? AND expires_at>UTC_TIMESTAMP(6) AND attempts<5 FOR UPDATE`, v.Email).Scan(&stored)
	if e != nil {
		fail(w, 401, "验证码无效或已过期")
		return
	}
	if _, e = tx.ExecContext(ctx, `UPDATE email_codes SET attempts=attempts+1 WHERE email=?`, v.Email); e != nil {
		fail(w, 500, "验证失败")
		return
	}
	if !hmac.Equal([]byte(stored), []byte(hash(v.Email+":"+v.Code))) {
		tx.Commit()
		fail(w, 401, "验证码无效或已过期")
		return
	}
	rows, e := tx.QueryContext(ctx, `SELECT id FROM orders WHERE email=? ORDER BY created_at DESC LIMIT 100 FOR UPDATE`, v.Email)
	if e != nil {
		fail(w, 500, "查询失败")
		return
	}
	ids := []string{}
	for rows.Next() {
		var id string
		if rows.Scan(&id) != nil {
			rows.Close()
			fail(w, 500, "查询失败")
			return
		}
		ids = append(ids, id)
	}
	e = rows.Err()
	rows.Close()
	if e != nil {
		fail(w, 500, "查询失败")
		return
	}
	out := []map[string]string{}
	for _, id := range ids {
		token := random()
		if _, e = tx.ExecContext(ctx, `UPDATE orders SET token_hash=? WHERE id=?`, hash(token), id); e != nil {
			fail(w, 500, "查询失败")
			return
		}
		out = append(out, map[string]string{"id": id, "access_token": token})
	}
	if _, e = tx.ExecContext(ctx, `DELETE FROM email_codes WHERE email=?`, v.Email); e != nil {
		fail(w, 500, "验证失败")
		return
	}
	if tx.Commit() != nil {
		fail(w, 500, "验证失败")
		return
	}
	reply(w, 200, out)
}
func (a *app) sendMailJob(ctx context.Context) {
	if env("SMTP_HOST") == "" {
		return
	}
	tx, e := a.db.BeginTx(ctx, nil)
	if e != nil {
		return
	}
	defer tx.Rollback()
	var jid int64
	var id, email string
	e = tx.QueryRowContext(ctx, `SELECT j.id,o.id,o.email FROM jobs j JOIN orders o ON o.id=j.order_id WHERE j.kind='mail' AND NOT j.done AND j.next_at<=now() ORDER BY j.id LIMIT 1 FOR UPDATE SKIP LOCKED`).Scan(&jid, &id, &email)
	if e != nil {
		return
	}
	rows, e := tx.QueryContext(ctx, `SELECT ciphertext FROM gift_cards WHERE order_id=? ORDER BY id`, id)
	if e != nil {
		return
	}
	codes := []string{}
	for rows.Next() {
		var c string
		if rows.Scan(&c) != nil {
			rows.Close()
			return
		}
		s, e := a.decrypt(c)
		if e != nil {
			rows.Close()
			return
		}
		codes = append(codes, s)
	}
	e = rows.Err()
	rows.Close()
	if e != nil {
		return
	}
	e = sendMail(email, "GC gift card delivery", "订单 "+id+" 已确认收款。\n礼品卡兑换码：\n"+strings.Join(codes, "\n")+"\n请妥善保管，请勿转发此邮件。")
	_, err := tx.ExecContext(ctx, `UPDATE jobs SET done=?,attempts=attempts+1,next_at=now()+INTERVAL 5 MINUTE WHERE id=?`, e == nil, jid)
	if err == nil {
		tx.Commit()
	}
}
