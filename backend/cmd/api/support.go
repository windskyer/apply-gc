package main

import (
	"context"
	"encoding/hex"
	"fmt"
	"html"
	"net/http"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
)

type supportMessage struct {
	Staff bool   `json:"staff"`
	Body  string `json:"body"`
}

func supportText(visitor, body string) string {
	return fmt.Sprintf(`💬 <b>网页咨询</b>
👤 访客 <code>%s</code>

<blockquote>%s</blockquote>

↩️ <i>点「回复」即可答复顾客</i>`, html.EscapeString(visitor), html.EscapeString(body))
}

func (a *app) supportChat(w http.ResponseWriter, r *http.Request) {
	token, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
	if _, err := hex.DecodeString(token); !ok || len(token) != 64 || err != nil {
		fail(w, 401, "会话无效，请刷新页面")
		return
	}
	chat, err := strconv.ParseInt(a.chat, 10, 64)
	if err != nil || chat == 0 || a.bot == "" || len(a.support) == 0 {
		fail(w, 503, "人工客服暂未开放")
		return
	}
	key := hash(token)
	ctx := r.Context()
	if r.Method == "POST" {
		var input struct {
			Body string `json:"body"`
		}
		if !decode(w, r, &input) {
			return
		}
		body := strings.TrimSpace(input.Body)
		if body == "" || utf8.RuneCountInString(body) > 300 {
			fail(w, 400, "请输入 1～300 字")
			return
		}
		// Finish saving the Telegram mapping even if the browser disconnects.
		send, cancel := context.WithTimeout(context.WithoutCancel(ctx), 12*time.Second)
		defer cancel()
		var sent sentMessage
		payload := map[string]any{
			"chat_id":              chat,
			"parse_mode":           "HTML",
			"text":                 supportText(key[:10], body),
			"link_preview_options": map[string]bool{"is_disabled": true},
		}
		if err := a.telegramCall(send, "sendMessage", payload, &sent); err != nil || sent.ID <= 0 {
			fail(w, 502, "发送未确认，请稍后重试")
			return
		}
		save, done := context.WithTimeout(context.WithoutCancel(ctx), 4*time.Second)
		defer done()
		if _, err := a.db.ExecContext(save, `INSERT INTO support_messages(session_hash,chat_id,message_id,staff,body) VALUES(?,?,?,0,?)`, key, chat, sent.ID, body); err != nil {
			fail(w, 500, "已发送但保存失败，请重新联系")
			return
		}
		reply(w, 200, supportMessage{Body: body})
		return
	}
	rows, err := a.db.QueryContext(ctx, `SELECT staff,body FROM (SELECT id,staff,body FROM support_messages WHERE session_hash=? AND created_at>UTC_TIMESTAMP()-INTERVAL 7 DAY ORDER BY id DESC LIMIT 100) recent ORDER BY id`, key)
	if err != nil {
		fail(w, 500, "读取对话失败")
		return
	}
	defer rows.Close()
	messages := []supportMessage{}
	for rows.Next() {
		var m supportMessage
		if rows.Scan(&m.Staff, &m.Body) != nil {
			fail(w, 500, "读取对话失败")
			return
		}
		messages = append(messages, m)
	}
	if rows.Err() != nil {
		fail(w, 500, "读取对话失败")
		return
	}
	reply(w, 200, messages)
}

type supportReply struct {
	ID     int64              `json:"message_id"`
	Chat   struct{ ID int64 } `json:"chat"`
	From   struct{ ID int64 } `json:"from"`
	Text   string             `json:"text"`
	Parent sentMessage        `json:"reply_to_message"`
}

func (a *app) receiveSupport(ctx context.Context, m supportReply) error {
	body := strings.TrimSpace(m.Text)
	if m.ID <= 0 || m.Parent.ID <= 0 || body == "" || m.From.ID <= 0 || !a.support[m.From.ID] || strconv.FormatInt(m.Chat.ID, 10) != a.chat {
		return nil
	}
	_, err := a.db.ExecContext(ctx, `INSERT INTO support_messages(session_hash,chat_id,message_id,staff,body)
 SELECT session_hash,chat_id,?,1,? FROM support_messages AS source
 WHERE chat_id=? AND message_id=? AND staff=0 AND created_at>UTC_TIMESTAMP()-INTERVAL 7 DAY
 ON DUPLICATE KEY UPDATE message_id=support_messages.message_id`, m.ID, body, m.Chat.ID, m.Parent.ID)
	return err
}

func (a *app) expireSupport(ctx context.Context) {
	ticker := time.NewTicker(time.Hour)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			a.db.ExecContext(ctx, "DELETE FROM support_messages WHERE created_at<=UTC_TIMESTAMP()-INTERVAL 7 DAY")
		}
	}
}
