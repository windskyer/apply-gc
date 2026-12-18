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
	return a.sendCard(ctx, payload, nil)
}
func (a *app) sendCard(ctx context.Context, payload map[string]any, result *sentMessage) error {
	var target any
	if result != nil {
		target = result
		result.Photo = true
	}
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
	err = a.telegramRequest(ctx, "sendPhoto", form.FormDataContentType(), body.Bytes(), target)
	// Retry as text only on a definitive rejection, never on an ambiguous timeout.
	if errors.Is(err, errPhotoRejected) {
		if result != nil {
			result.Photo = false
		}
		return a.telegramCall(ctx, "sendMessage", payload, target)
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
	detail := "🔎 <b>请核对微信到账金额和备注中的订单号</b>\n确认收款后，系统将立即发卡。"
	switch status {
	case "confirmed":
		title = "✅ 已确认收款"
		detail = "📦 <b>兑换码已交付</b>\n买家可在商城查单并复制兑换码。"
		if mailEnabled {
			detail += "\n📨 发卡邮件已加入发送队列。"
		} else {
			detail += "\n📨 邮件服务未配置，配置后将继续发送。"
		}
	case "rejected":
		title = "❌ 未确认收款"
		detail = "📦 <b>库存已释放</b>\n本次未发卡，无需发送兑换码。"
	}
	text := fmt.Sprintf(`<b>%s · GC</b>
💰 订单金额　<b>¥ %d.%02d</b>

🧾 订单号　<code>%s</code>
🎁 商品　%s
📧 邮箱　<code>%s</code>

%s`, title, amount/100, amount%100, html.EscapeString(id), html.EscapeString(name), html.EscapeString(email), detail)
	if actor != 0 {
		text += fmt.Sprintf("\n\n👤 处理人　<code>%d</code>", actor)
	}
	return text
}
func telegramOrderPayload(chat, id, name, email string, amount int64) map[string]any {
	return map[string]any{"chat_id": chat, "parse_mode": "HTML", "text": telegramOrderText(id, name, email, amount, "review", 0, false), "reply_markup": map[string]any{"inline_keyboard": [][]any{{map[string]string{"text": "✅ 确认收款并发卡", "callback_data": "gc:confirm:" + id}, map[string]string{"text": "❌ 未收款", "callback_data": "gc:reject:" + id}}}}}
}

func telegramRefundPayload(chat, id, product string, amount int64, delivery, reason string) map[string]any {
	status := "发卡状态待核实"
	check := "请核实微信到账记录和兑换码使用情况。"
	switch delivery {
	case "delivered":
		status = "已发卡"
	case "pending":
		status = "未发卡 · 已暂停发卡"
		check = "请核对微信到账金额和付款备注中的订单号。"
	}
	text := fmt.Sprintf(`<b>↩️ 全额退款申请 · 待审核</b>
💰 退款金额　<b>¥ %d.%02d</b>

🧾 订单号　<code>%s</code>
🎁 商品　%s
📦 发卡状态　<b>%s</b>

💬 <b>买家说明</b>
<blockquote>%s</blockquote>
🔎 %s
通过后需在微信手动退款。`, amount/100, amount%100, html.EscapeString(id), html.EscapeString(product), status, html.EscapeString(reason), check)
	buttons := [][]map[string]string{{
		{"text": "✅ 同意退款", "callback_data": "rf:approved:" + id},
		{"text": "❌ 未核实到账 · 驳回", "callback_data": "rf:rejected:" + id},
	}}
	return map[string]any{"chat_id": chat, "parse_mode": "HTML", "text": text, "reply_markup": map[string]any{"inline_keyboard": buttons}}
}

func (a *app) handleTelegramCallback(ctx context.Context, c telegramCallback) {
	answer := func(text string) {
		if err := a.telegramCall(ctx, "answerCallbackQuery", map[string]any{"callback_query_id": c.ID, "text": text}, nil); err != nil {
			slog.Error("telegram_callback.answer_failed", "error", err)
		}
	}
	if parts := strings.Split(c.Data, ":"); len(parts) == 3 && parts[0] == "rf" {
		if !a.admins[c.From.ID] || strconv.FormatInt(c.Message.Chat.ID, 10) != a.chat || !validOrderID(parts[2]) || (parts[1] != "approved" && parts[1] != "rejected") {
			answer("无权操作或按钮失效")
			return
		}
		v := refundChange{Action: parts[1]}
		msg := "已同意，请在微信退款后到后台登记流水号"
		if v.Action == "rejected" {
			v.Detail = "未核实到对应微信收款，请联系商家核对。"
			msg = "已驳回退款申请"
		}
		defer a.trackCallback(ctx, c, parts[2], true)
		if err := a.changeRefund(ctx, parts[2], v, "", c.From.ID); err != nil {
			answer("处理失败，请到后台核对状态")
			return
		}
		answer(msg)
		return
	}
	v, authorized := a.callbackReview(c)
	if !authorized {
		slog.Warn("telegram_callback.denied", "actor", c.From.ID)
		answer("⛔ 无权操作或按钮已失效")
		return
	}
	// Answer before editing the message so Telegram stops the button spinner.
	defer a.trackCallback(ctx, c, v.OrderID, false)
	if err := a.review(ctx, v); err != nil {
		slog.Error("telegram_callback.review_failed", "order_id", v.OrderID, "error", err)
		answer("⚠️ 处理未完成，请核对订单状态后重试")
		return
	}
	answer("✅ 订单已处理，正在更新消息")
}

func (a *app) telegramPoll(ctx context.Context) {
	if a.bot == "" {
		return
	}
	var offset int64
	for ctx.Err() == nil {
		var updates []struct {
			ID       int64             `json:"update_id"`
			Message  *supportReply     `json:"message"`
			Callback *telegramCallback `json:"callback_query"`
		}
		err := a.telegramCall(ctx, "getUpdates", map[string]any{"offset": offset, "timeout": 25, "allowed_updates": []string{"callback_query", "message"}}, &updates)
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
			if m := update.Message; m != nil {
				if err := a.receiveSupport(ctx, *m); err != nil {
					slog.Error("support.receive_failed", "update_id", update.ID)
					time.Sleep(time.Second)
					break
				}
			}
			offset = update.ID + 1
		}
	}
}
