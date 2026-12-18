package main

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"
)

func TestTelegramCallbackAuthorization(t *testing.T) {
	a := &app{chat: "-123", admins: map[int64]bool{42: true}}
	var c telegramCallback
	c.From.ID = 42
	c.Message.Chat.ID = -123
	c.Data = "gc:confirm:A3K9P2"
	if v, ok := a.callbackReview(c); !ok || v.Actor != 42 || v.Action != "confirm" {
		t.Fatal("valid callback rejected")
	}
	c.From.ID = 7
	if _, ok := a.callbackReview(c); ok {
		t.Fatal("unauthorized actor accepted")
	}
	c.From.ID = 42
	c.Message.Chat.ID = -456
	if _, ok := a.callbackReview(c); ok {
		t.Fatal("wrong chat accepted")
	}
	c.Message.Chat.ID = -123
	for _, data := range []string{"gc:confirm:12345678", "gc:confirm:" + strings.Repeat("a", 24), "confirm:123", "gc:delete:" + strings.Repeat("a", 24), "gc:confirm:"} {
		c.Data = data
		if _, ok := a.callbackReview(c); ok {
			t.Fatal("invalid callback accepted")
		}
	}
}

func TestTelegramCallDiagnostics(t *testing.T) {
	old := telegramClient
	t.Cleanup(func() { telegramClient = old })
	a := &app{bot: "secret-bot-token"}
	for _, tc := range []struct {
		name, body, want string
		status           int
	}{
		{"success", `{"ok":true,"result":{}}`, "", 200},
		{"chat_not_found", `{"ok":false,"error_code":400,"description":"Bad Request: chat not found"}`, "chat not found", 400},
		{"forbidden", `{"ok":false,"error_code":403,"description":"Forbidden: bot was blocked by the user"}`, "blocked", 403},
		{"redaction", `{"ok":false,"error_code":401,"description":"invalid secret-bot-token"}`, "[REDACTED]", 401},
		{"invalid_json", `not json`, "invalid JSON", 502},
	} {
		t.Run(tc.name, func(t *testing.T) {
			telegramClient = &http.Client{Transport: mailTransport(func(r *http.Request) (*http.Response, error) {
				if r.URL.Path != "/botsecret-bot-token/sendMessage" {
					t.Fatal("wrong endpoint")
				}
				return &http.Response{StatusCode: tc.status, Body: io.NopCloser(strings.NewReader(tc.body)), Header: make(http.Header)}, nil
			})}
			err := a.telegramCall(context.Background(), "sendMessage", map[string]string{"chat_id": "123", "text": "test"}, nil)
			if tc.want == "" {
				if err != nil {
					t.Fatal(err)
				}
				return
			}
			if err == nil || !strings.Contains(err.Error(), tc.want) || strings.Contains(err.Error(), a.bot) {
				t.Fatalf("unexpected diagnostics: %v", err)
			}
		})
	}
	telegramClient = &http.Client{Transport: mailTransport(func(r *http.Request) (*http.Response, error) { return nil, errors.New("network failed " + a.bot) })}
	err := a.telegramCall(context.Background(), "sendMessage", nil, nil)
	if err == nil || !strings.Contains(err.Error(), "network failed") || strings.Contains(err.Error(), a.bot) {
		t.Fatalf("unsafe network diagnostics: %v", err)
	}
}

func TestTelegramOrderButtons(t *testing.T) {
	payload := telegramOrderPayload("-123", "ABC123", "Apple $20", "buyer@example.com", 14000)
	body, err := json.Marshal(payload)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"ABC123", "140.00", "buyer@example.com", "✅ 确认收款", "❌ 未收款", "gc:confirm:ABC123", "gc:reject:ABC123"} {
		if !strings.Contains(string(body), want) {
			t.Fatalf("missing %s", want)
		}
	}
}
func TestTelegramUnauthorizedCallbackDoesNotAccessDB(t *testing.T) {
	old := telegramClient
	t.Cleanup(func() { telegramClient = old })
	calls := 0
	telegramClient = &http.Client{Transport: mailTransport(func(r *http.Request) (*http.Response, error) {
		calls++
		if !strings.HasSuffix(r.URL.Path, "/answerCallbackQuery") {
			t.Fatal("unauthorized callback changed message")
		}
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(`{"ok":true,"result":true}`)), Header: make(http.Header)}, nil
	})}
	a := &app{bot: "test-token", chat: "-123", admins: map[int64]bool{42: true}}
	var c telegramCallback
	c.From.ID = 7
	c.Message.Chat.ID = -123
	c.Data = "gc:confirm:ABC123"
	a.handleTelegramCallback(context.Background(), c)
	if calls != 1 {
		t.Fatalf("calls=%d", calls)
	}
}

func TestTelegramMessageStylesAndEscaping(t *testing.T) {
	for _, status := range []string{"review", "confirmed", "rejected"} {
		text := telegramOrderText("ABC123", "Apple <gift> & card", "buyer&test@example.com", 14001, status, 42, true)
		for _, want := range []string{"<b>", "<code>ABC123</code>", "140.01", "Apple &lt;gift&gt; &amp; card", "buyer&amp;test@example.com", "<code>42</code>"} {
			if !strings.Contains(text, want) {
				t.Fatalf("%s missing %s", status, want)
			}
		}
		if strings.Contains(text, "<gift>") {
			t.Fatal("unescaped product")
		}
		switch status {
		case "review":
			if !strings.Contains(text, "待核实收款") {
				t.Fatal(text)
			}
		case "confirmed":
			if !strings.Contains(text, "已加入发送队列") || strings.Contains(text, "邮件已送达") {
				t.Fatal(text)
			}
		case "rejected":
			if !strings.Contains(text, "库存已释放") || strings.Contains(text, "发送队列") {
				t.Fatal(text)
			}
		}
	}
	if text := telegramOrderText("ABC123", "Apple", "buyer@example.com", 14000, "confirmed", 42, false); !strings.Contains(text, "服务未配置") {
		t.Fatal(text)
	}
	if telegramOrderPayload("123", "ABC123", "Apple", "buyer@example.com", 14000)["parse_mode"] != "HTML" {
		t.Fatal("HTML mode missing")
	}
}

func TestTelegramPhotoFallback(t *testing.T) {
	old := telegramClient
	t.Cleanup(func() { telegramClient = old })
	calls := 0
	telegramClient = &http.Client{Transport: mailTransport(func(r *http.Request) (*http.Response, error) {
		calls++
		switch calls {
		case 1:
			if !strings.HasSuffix(r.URL.Path, "/sendPhoto") || r.ParseMultipartForm(1<<20) != nil || len(r.MultipartForm.File["photo"]) != 1 || !strings.Contains(r.FormValue("caption"), "ABC123") {
				t.Fatal("invalid photo notification")
			}
			return &http.Response{StatusCode: 400, Body: io.NopCloser(strings.NewReader(`{"ok":false,"error_code":400}`))}, nil
		case 2:
			if !strings.HasSuffix(r.URL.Path, "/sendMessage") {
				t.Fatal("expected text fallback")
			}
		default:
			t.Fatal("unexpected retry")
		}
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(`{"ok":true}`))}, nil
	})}
	a := &app{bot: "test-token"}
	err := a.sendTelegramCard(context.Background(), telegramOrderPayload("123", "ABC123", "Apple", "buyer@example.com", 14000))
	if err != nil || calls != 2 {
		t.Fatalf("calls=%d err=%v", calls, err)
	}
}

func TestTelegramSyncPayload(t *testing.T) {
	for _, tc := range []struct {
		payment, refund string
		card, buttons   bool
		want            string
	}{
		{"confirmed", "none", false, false, "已确认收款"},
		{"rejected", "none", false, false, "未确认收款"},
		{"review", "pending", false, false, "退款审核中"},
		{"confirmed", "approved", true, false, "人工退款"},
		{"confirmed", "refunded", false, false, "已全额退款"},
		{"confirmed", "refunded", true, false, "已全额退款"},
		{"review", "rejected", true, false, "已驳回"},
		{"review", "rejected", false, true, "待核实收款"},
	} {
		for _, photo := range []bool{false, true} {
			e := telegramEdit{sentMessage: sentMessage{ID: 23, Photo: photo}, id: "ABC123", payment: tc.payment, refund: tc.refund, refundCard: tc.card}
			method, p := e.payload("-123")
			wantMethod, key := "editMessageText", "text"
			if photo {
				wantMethod, key = "editMessageCaption", "caption"
			}
			if method != wantMethod || !strings.Contains(p[key].(string), tc.want) || p["message_id"] != int64(23) {
				t.Errorf("bad edit %v", p)
			}
			markup, _ := json.Marshal(p["reply_markup"])
			if strings.Contains(string(markup), "gc:confirm:") != tc.buttons {
				t.Errorf("wrong buttons %s", markup)
			}
		}
	}
}

func TestTelegramEditSource(t *testing.T) {
	e := telegramEdit{id: "ABC123", payment: "confirmed", refund: "none", at: sql.NullTime{Valid: true, Time: time.Date(2026, 12, 18, 18, 0, 0, 0, time.UTC)}}
	for actor, source := range map[int64]string{0: "管理后台", 42: "Telegram"} {
		e.actor = actor
		_, p := e.payload("123")
		text := p["text"].(string)
		if !strings.Contains(text, "操作来源："+source) || !strings.Contains(text, "2026-12-19 02:00:00") {
			t.Fatal(text)
		}
	}
}

func TestRefundSummary(t *testing.T) {
	e := telegramEdit{id: "M7M0NF", name: "Apple & GC", amount: 14000, refund: "refunded"}
	_, p := e.payload("123")
	if p["text"] != "✅ <b>已全额退款</b>\n\n💰 退款金额　<b>¥140.00</b>\n🧾 订单号　<code>M7M0NF</code>\n🎁 商　品　Apple &amp; GC" {
		t.Fatal(p)
	}
}
