package main

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

type mailTransport func(*http.Request) (*http.Response, error)

func (f mailTransport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestResendMail(t *testing.T) {
	t.Setenv("RESEND_API_KEY", "test-key")
	t.Setenv("RESEND_FROM_EMAIL", "GC <noreply@flftuu.com>")
	old := mailClient
	t.Cleanup(func() { mailClient = old })
	for _, status := range []int{200, 401, 429, 500} {
		mailClient = &http.Client{Transport: mailTransport(func(r *http.Request) (*http.Response, error) {
			if r.URL.String() != "https://api.resend.com/emails" || r.Method != "POST" || r.Header.Get("Authorization") != "Bearer test-key" || r.Header.Get("Content-Type") != "application/json" {
				t.Fatal("invalid Resend request")
			}
			var payload struct {
				From    string
				To      []string
				Subject string
				Text    string
			}
			if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
				t.Fatal(err)
			}
			if payload.From != "GC <noreply@flftuu.com>" || len(payload.To) != 1 || payload.To[0] != "buyer@example.com" || payload.Subject != "验证码" || payload.Text != "123456" {
				t.Fatalf("unexpected payload: %+v", payload)
			}
			return &http.Response{StatusCode: status, Body: io.NopCloser(strings.NewReader(`{"id":"test"}`))}, nil
		})}
		err := sendMail(context.Background(), "buyer@example.com", "验证码", "123456")
		if (err != nil) != (status != 200) {
			t.Fatalf("status %d: %v", status, err)
		}
	}
	t.Setenv("RESEND_API_KEY", "")
	if mailConfigured() {
		t.Fatal("mail enabled without API key")
	}
	if sendMail(context.Background(), "buyer@example.com", "验证码", "123456") == nil {
		t.Fatal("missing configuration accepted")
	}
}

func TestResendOrderMailRequiresConfiguration(t *testing.T) {
	t.Setenv("RESEND_API_KEY", "")
	t.Setenv("RESEND_FROM_EMAIL", "")
	w := httptest.NewRecorder()
	(&app{}).resendOrderMail(w, httptest.NewRequest("POST", "/", nil))
	if w.Code != 503 {
		t.Fatalf("status=%d", w.Code)
	}
}

func TestResendDetailedErrors(t *testing.T) {
	t.Setenv("RESEND_API_KEY", "private-api-key")
	t.Setenv("RESEND_FROM_EMAIL", "sender@example.com")
	old := mailClient
	t.Cleanup(func() { mailClient = old })
	for _, tc := range []struct {
		name, body string
		status     int
		want       string
	}{
		{"authentication", `{"name":"validation_error","message":"API key is invalid"}`, 401, "API key is invalid"},
		{"sender", `{"name":"validation_error","message":"sender domain is not verified"}`, 403, "sender domain is not verified"},
		{"sensitive", `{"name":"validation_error","message":"private-api-key buyer@example.com SECRET-CARD","payload":"SHOULD-NOT-LOG"}`, 401, "[REDACTED]"},
		{"html", `<html>private-api-key SECRET-CARD</html>`, 502, "invalid_json"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			mailClient = &http.Client{Transport: mailTransport(func(r *http.Request) (*http.Response, error) {
				headers := make(http.Header)
				headers.Set("X-Request-ID", "provider-123")
				headers.Set("Retry-After", "60")
				return &http.Response{StatusCode: tc.status, Body: io.NopCloser(strings.NewReader(tc.body)), Header: headers}, nil
			})}
			err := sendMail(context.Background(), "buyer@example.com", "Gift delivery", "SECRET-CARD")
			if err == nil || !strings.Contains(err.Error(), tc.want) || !strings.Contains(err.Error(), "provider-123") {
				t.Fatalf("missing diagnostics: %v", err)
			}
			for _, secret := range []string{"private-api-key", "buyer@example.com", "SECRET-CARD", "SHOULD-NOT-LOG"} {
				if strings.Contains(err.Error(), secret) {
					t.Fatalf("leaked %s", secret)
				}
			}
		})
	}
}
