package main

import (
	"context"
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"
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
