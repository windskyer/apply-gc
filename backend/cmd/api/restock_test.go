package main

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"
)

func TestRestockTelegram(t *testing.T) {
	old := telegramClient
	t.Cleanup(func() { telegramClient = old })
	telegramClient = &http.Client{Transport: mailTransport(func(r *http.Request) (*http.Response, error) {
		if !strings.HasSuffix(r.URL.Path, "/sendPhoto") || r.ParseMultipartForm(1<<20) != nil || len(r.MultipartForm.File["photo"]) != 1 {
			t.Fatal("missing reservation banner")
		}
		if r.FormValue("chat_id") != "123" || r.FormValue("reply_markup") != "" || r.FormValue("parse_mode") != "HTML" {
			t.Fatal("wrong destination, format or payment actions")
		}
		for _, part := range []string{"🔔", "📧", "💰", "R42", "A &amp; B", "us20", "$20 × 3", "¥140.05", "¥420.15", "buyer@example.com", "2026-12-18 01:00:00"} {
			if !strings.Contains(r.FormValue("caption"), part) {
				t.Errorf("missing %s", part)
			}
		}
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(`{"ok":true}`))}, nil
	})}
	a := app{bot: "test", chat: "123"}
	n := restockNotice{id: 42, name: "A & B", face: 20, price: 14005, created: time.Date(2026, 12, 17, 17, 0, 0, 0, time.UTC), restockRequest: restockRequest{ProductID: "us20", Quantity: 3, Email: "buyer@example.com"}}
	if err := a.notifyRestock(context.Background(), n); err != nil {
		t.Fatal(err)
	}
}

func TestRestockConfirmation(t *testing.T) {
	t.Setenv("RESEND_API_KEY", "test")
	t.Setenv("RESEND_FROM_EMAIL", "shop@example.com")
	old := mailClient
	t.Cleanup(func() { mailClient = old })
	mailClient = &http.Client{Transport: mailTransport(func(r *http.Request) (*http.Response, error) {
		var m struct {
			To                  []string
			Text, HTML, Subject string
		}
		if err := json.NewDecoder(r.Body).Decode(&m); err != nil {
			t.Fatal(err)
		}
		if len(m.To) != 1 || m.To[0] != "buyer@example.com" || !strings.Contains(m.Subject, "R42") {
			t.Fatal("wrong recipient or subject")
		}
		for _, body := range []string{m.Text, m.HTML} {
			for _, part := range []string{"R42", "2026-12-18 01:00:00", "北京时间", "¥140.05", "¥420.15", "等待补货", "无需付款", "3 张", "到货时间尚未确定"} {
				if !strings.Contains(body, part) {
					t.Errorf("missing %s", part)
				}
			}
		}
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader("{}"))}, nil
	})}
	n := restockNotice{id: 42, name: "Apple", price: 14005, created: time.Date(2026, 12, 17, 17, 0, 0, 0, time.UTC), restockRequest: restockRequest{Quantity: 3, Email: "buyer@example.com"}}
	if err := n.sendConfirmation(context.Background()); err != nil {
		t.Fatal(err)
	}
}

func TestProgressMail(t *testing.T) {
	t.Setenv("RESEND_API_KEY", "test")
	t.Setenv("RESEND_FROM_EMAIL", "shop@example.com")
	old := mailClient
	t.Cleanup(func() { mailClient = old })
	updated := time.Date(2026, 12, 17, 17, 0, 0, 0, time.UTC)
	for stage, title := range progressTitles {
		t.Run(stage, func(t *testing.T) {
			v := reservation{ID: 42, Product: "Apple", Email: "buyer@example.com", Quantity: 2, Updated: &updated, progress: progress{Stage: stage, Note: "A <B>"}}
			if stage == "sourcing" {
				v.ETA = "2027-01-01T15:00"
			}
			mailClient = &http.Client{Transport: mailTransport(func(r *http.Request) (*http.Response, error) {
				var m struct {
					To                  []string
					Text, HTML, Subject string
				}
				if err := json.NewDecoder(r.Body).Decode(&m); err != nil {
					t.Fatal(err)
				}
				if len(m.To) != 1 || m.To[0] != v.Email || !strings.Contains(m.Subject, title) || !strings.Contains(m.HTML, "A &lt;B&gt;") {
					t.Fatal("wrong recipient, title or escaping")
				}
				for _, body := range []string{m.Text, m.HTML} {
					if !strings.Contains(body, "R42") || !strings.Contains(body, "2026-12-18 01:00") || strings.Contains(body, "2027-01-01 15:00") != (stage == "sourcing") {
						t.Fatal("incorrect reservation or time")
					}
				}
				return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader("{}"))}, nil
			})}
			if err := v.notifyProgress(context.Background()); err != nil {
				t.Fatal(err)
			}
		})
	}
}
