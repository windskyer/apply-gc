package main

import (
	"bytes"
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"io"
	"log/slog"
	"mime/multipart"
	"net/http"
	"strconv"
	"strings"
	"time"
)

type telegramCallback struct {
	ID   string `json:"id"`
	Data string `json:"data"`
	From struct {
		ID int64 `json:"id"`
	} `json:"from"`
	Message struct {
		ID    int64             `json:"message_id"`
		Photo []json.RawMessage `json:"photo"`
		Chat  struct {
			ID int64 `json:"id"`
		} `json:"chat"`
	} `json:"message"`
}

func (a *app) callbackReview(c telegramCallback) (review, bool) {
	parts := strings.Split(c.Data, ":")
	if a.chat == "" || !a.admins[c.From.ID] || strconv.FormatInt(c.Message.Chat.ID, 10) != a.chat || len(parts) != 3 || parts[0] != "gc" || (parts[1] != "confirm" && parts[1] != "reject") || !validOrderID(parts[2]) {
		return review{}, false
	}
	return review{parts[2], parts[1], c.From.ID}, true
}

//go:embed templates/telegram.png
var telegramBanner []byte

var telegramClient = &http.Client{Timeout: 40 * time.Second}

// Sanitize errors before returning them: request URLs contain the Bot token.
func (a *app) telegramCall(ctx context.Context, method string, payload any, result any) error {
	body, err := json.Marshal(payload)
	if err != nil {
		return err
	}
	return a.telegramRequest(ctx, method, "application/json", body, result)
}

func (a *app) sendTelegramCard(ctx context.Context, payload map[string]any) error {
	var body bytes.Buffer
	form := multipart.NewWriter(&body)
	fields := map[string]string{"chat_id": payload["chat_id"].(string), "caption": payload["text"].(string), "parse_mode": "HTML"}
	if markup, ok := payload["reply_markup"]; ok {
		keyboard, err := json.Marshal(markup)
		if err != nil {
			return err
		}
		fields["reply_markup"] = string(keyboard)
	}
	for key, value := range fields {
		if err := form.WriteField(key, value); err != nil {
			return err
		}
	}
	file, err := form.CreateFormFile("photo", "gc.png")
	if err != nil {
		return err
	}
	if _, err = file.Write(telegramBanner); err != nil {
		return err
	}
	if err = form.Close(); err != nil {
		return err
	}
	err = a.telegramRequest(ctx, "sendPhoto", form.FormDataContentType(), body.Bytes(), nil)
	// Retry as text only on a definitive rejection, never on an ambiguous timeout.
	if errors.Is(err, errPhotoRejected) {
		return a.telegramCall(ctx, "sendMessage", payload, nil)
	}
	return err
}

var errPhotoRejected = errors.New("Telegram rejected photo")

func (a *app) telegramRequest(ctx context.Context, method, contentType string, body []byte, result any) error {
	req, err := http.NewRequestWithContext(ctx, "POST", "https://api.telegram.org/bot"+a.bot+"/"+method, bytes.NewReader(body))
	if err != nil {
		return errors.New("invalid Telegram request")
	}
	req.Header.Set("Content-Type", contentType)
	resp, err := telegramClient.Do(req)
	if err != nil {
		return fmt.Errorf("Telegram connection failed: %s", strings.ReplaceAll(err.Error(), a.bot, "[REDACTED]"))
	}
	defer resp.Body.Close()
	var envelope struct {
		OK          bool            `json:"ok"`
		ErrorCode   int             `json:"error_code"`
		Description string          `json:"description"`
		Result      json.RawMessage `json:"result"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 4<<20)).Decode(&envelope); err != nil {
		return fmt.Errorf("Telegram returned invalid JSON (HTTP %d)", resp.StatusCode)
	}
	if resp.StatusCode != 200 || !envelope.OK {
		if method == "sendPhoto" && (envelope.ErrorCode == 400 || envelope.ErrorCode == 403) {
			return errPhotoRejected
		}
		description := strings.ReplaceAll(envelope.Description, a.bot, "[REDACTED]")
		return fmt.Errorf("Telegram API rejected request: HTTP %d code=%d description=%q", resp.StatusCode, envelope.ErrorCode, description)
	}
	if result != nil {
		return json.Unmarshal(envelope.Result, result)
	}
	return nil
}

// Telegram supports a small HTML subset; every dynamic field is escaped.
func telegramOrderText(id, name, email string, amount int64, status string, actor int64, mailEnabled bool) string {
	title := "🧾 待核实收款"
	detail := "🔎 <b>核对微信收款记录</b>\n请核对到账金额和付款备注中的订单号。确认收款后将立即发卡。"
	switch status {
	case "confirmed":
		title = "✅ 已确认收款"
		detail = "📦 <b>兑换码已交付</b>\n买家可在商城查询订单并复制兑换码。"
		if mailEnabled {
			detail += "\n📨 发卡邮件已加入发送队列。"
		} else {
			detail += "\n📨 邮件服务未配置，配置后将继续发送。"
		}
	case "rejected":
		title = "❌ 未确认收款"
		detail = "📦 <b>库存已释放</b>\n订单未通过审核，未发放兑换码。"
	}
	text := fmt.Sprintf(`<b>%s · GC</b>
💰 订单金额: <b>¥ %d.%02d</b>

🧾 订单号: <code>%s</code>
🎁 商品: %s
📧 邮箱: <code>%s</code>

%s`, title, amount/100, amount%100, html.EscapeString(id), html.EscapeString(name), html.EscapeString(email), detail)
	if actor != 0 {
		text += fmt.Sprintf("\n\n👤 处理人: <code>%d</code>", actor)
	}
	return text
}
func telegramOrderPayload(chat, id, name, email string, amount int64) map[string]any {
	return map[string]any{"chat_id": chat, "parse_mode": "HTML", "text": telegramOrderText(id, name, email, amount, "review", 0, false), "reply_markup": map[string]any{"inline_keyboard": [][]any{{map[string]string{"text": "✅ 确认收款", "callback_data": "gc:confirm:" + id}, map[string]string{"text": "❌ 未收款", "callback_data": "gc:reject:" + id}}}}}
}

func (a *app) handleTelegramCallback(ctx context.Context, c telegramCallback) {
	answer := func(text string) {
		if err := a.telegramCall(ctx, "answerCallbackQuery", map[string]any{"callback_query_id": c.ID, "text": text}, nil); err != nil {
			slog.Error("telegram_callback.answer_failed", "error", err)
		}
	}
	v, authorized := a.callbackReview(c)
	if !authorized {
		slog.Warn("telegram_callback.denied", "actor", c.From.ID)
		answer("⛔ 无权操作或按钮已失效")
		return
	}
	// Answer before editing the message so Telegram stops the button spinner.
	if err := a.review(ctx, v); err != nil {
		slog.Error("telegram_callback.review_failed", "order_id", v.OrderID, "error", err)
		answer("⚠️ 处理未完成，请核对订单状态后重试")
		return
	}
	answer("✅ 订单已处理，正在更新消息")
	var name, email, status string
	var amount int64
	var actor int64
	err := a.db.QueryRowContext(ctx, `SELECT p.name,o.email,o.amount_cents,o.payment_status,COALESCE(o.reviewed_by,0) FROM orders o JOIN products p ON p.id=o.product_id WHERE o.id=?`, v.OrderID).Scan(&name, &email, &amount, &status, &actor)
	if err != nil {
		slog.Error("telegram_callback.read_failed", "order_id", v.OrderID, "error", err)
		return
	}
	text := telegramOrderText(v.OrderID, name, email, amount, status, actor, mailConfigured())
	if c.Message.ID == 0 {
		slog.Warn("telegram_callback.message_missing", "order_id", v.OrderID)
		return
	}
	method, field := "editMessageText", "text"
	if len(c.Message.Photo) > 0 {
		method, field = "editMessageCaption", "caption"
	}
	err = a.telegramCall(ctx, method, map[string]any{"chat_id": c.Message.Chat.ID, "message_id": c.Message.ID, "parse_mode": "HTML", field: text, "reply_markup": map[string]any{"inline_keyboard": [][]any{}}}, nil)
	if err != nil && !strings.Contains(err.Error(), "message is not modified") {
		slog.Error("telegram_callback.edit_failed", "order_id", v.OrderID, "error", err)
	}
}

func (a *app) telegramPoll(ctx context.Context) {
	if a.bot == "" {
		return
	}
	var offset int64
	for ctx.Err() == nil {
		var updates []struct {
			ID       int64             `json:"update_id"`
			Callback *telegramCallback `json:"callback_query"`
		}
		err := a.telegramCall(ctx, "getUpdates", map[string]any{"offset": offset, "timeout": 25, "allowed_updates": []string{"callback_query"}}, &updates)
		if err != nil {
			if ctx.Err() != nil {
				return
			}
			slog.Error("telegram_poll.failed", "error", err)
			select {
			case <-ctx.Done():
				return
			case <-time.After(5 * time.Second):
			}
			continue
		}
		for _, update := range updates {
			if c := update.Callback; c != nil {
				a.handleTelegramCallback(ctx, *c)
			}
			offset = update.ID + 1
		}
	}
}
