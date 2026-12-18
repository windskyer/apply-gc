package main

import (
	"context"
	"database/sql"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestSupportGuards(t *testing.T) {
	a := app{chat: "-42", bot: "mock", support: map[int64]bool{9: true}}
	for _, raw := range []string{
		`{"from":{"id":8},"chat":{"id":-42},"message_id":2,"reply_to_message":{"message_id":1},"text":"hi"}`,
		`{"from":{"id":9},"chat":{"id":-43},"message_id":2,"reply_to_message":{"message_id":1},"text":"hi"}`,
		`{"from":{"id":9},"chat":{"id":-42},"message_id":2,"text":"hi"}`,
	} {
		var m supportReply
		if err := json.Unmarshal([]byte(raw), &m); err != nil {
			t.Fatal(err)
		}
		if err := a.receiveSupport(context.Background(), m); err != nil {
			t.Fatal(err)
		}
	}
	w := httptest.NewRecorder()
	a.supportChat(w, httptest.NewRequest("GET", "/api/chat", nil))
	if w.Code != 401 {
		t.Fatal(w.Code)
	}
	old := telegramClient
	defer func() { telegramClient = old }()
	telegramClient = &http.Client{Transport: mailTransport(func(r *http.Request) (*http.Response, error) {
		data, _ := io.ReadAll(r.Body)
		if !strings.Contains(string(data), "hello") || strings.Contains(string(data), strings.Repeat("a", 64)) {
			t.Fatal("unexpected payload")
		}
		return nil, io.EOF
	})}
	if w := chatRequest(&a, "POST", "a"); w.Code != 502 {
		t.Fatal(w.Code)
	}
}

func chatRequest(a *app, method, key string) *httptest.ResponseRecorder {
	w := httptest.NewRecorder()
	r := httptest.NewRequest(method, "/api/chat", strings.NewReader(`{"body":"hello"}`))
	r.Header.Set("Authorization", "Bearer "+strings.Repeat(key, 64))
	a.supportChat(w, r)
	return w
}

func checkSupport(t *testing.T, db *sql.DB) {
	a := app{db: db, chat: "-42", bot: "mock", support: map[int64]bool{9: true}}
	old := telegramClient
	defer func() { telegramClient = old }()
	telegramClient = &http.Client{Transport: mailTransport(func(r *http.Request) (*http.Response, error) {
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(`{"ok":true,"result":{"message_id":1}}`))}, nil
	})}
	if w := chatRequest(&a, "POST", "a"); w.Code != 200 {
		t.Fatal(w.Body)
	}
	var m supportReply
	if err := json.Unmarshal([]byte(`{"from":{"id":9},"chat":{"id":-42},"message_id":2,"reply_to_message":{"message_id":1},"text":"您好"}`), &m); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		if err := a.receiveSupport(context.Background(), m); err != nil {
			t.Fatal(err)
		}
	}
	for key, count := range map[string]int{"a": 2, "b": 0} {
		w := chatRequest(&a, "GET", key)
		var history []supportMessage
		if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &history) != nil || len(history) != count || count > 0 && (!history[1].Staff || history[1].Body != "您好") {
			t.Fatal(w.Body)
		}
	}
}

func TestSupportText(t *testing.T) {
	got := supportText("aa278da6a8", "你好\n<b>&")
	want := "💬 <b>网页咨询</b>\n👤 访客 <code>aa278da6a8</code>\n\n<blockquote>你好\n&lt;b&gt;&amp;</blockquote>\n\n↩️ <i>点「回复」即可答复顾客</i>"
	if got != want {
		t.Fatal(got)
	}
}
