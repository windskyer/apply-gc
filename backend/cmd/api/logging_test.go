package main

import (
	"apply-gc/internal/logging"
	"bytes"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestRequestLogs(t *testing.T) {
	old := slog.Default()
	t.Cleanup(func() { slog.SetDefault(old) })
	var out bytes.Buffer
	slog.SetDefault(logging.New(&out, "json", "info"))
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/orders/{id}", func(w http.ResponseWriter, r *http.Request) {
		logging.From(r.Context()).Info("order.test")
		w.WriteHeader(409)
		w.WriteHeader(500)
		w.Write([]byte("private-response"))
	})
	r := httptest.NewRequest("GET", "/api/orders/ABC123?token=private-query", nil)
	r.Header.Set("Authorization", "Bearer private-auth")
	w := httptest.NewRecorder()
	requestLogging(mux).ServeHTTP(w, r)
	if w.Code != 409 || w.Header().Get("X-Request-ID") == "" {
		t.Fatal(w)
	}
	for _, value := range []string{"private-query", "private-auth", "private-response"} {
		if strings.Contains(out.String(), value) {
			t.Fatalf("leaked %s", value)
		}
	}
	if !strings.Contains(out.String(), "/api/orders/ABC123") {
		t.Fatal("actual order ID missing from route log")
	}
	if strings.Count(out.String(), w.Header().Get("X-Request-ID")) != 2 || !strings.Contains(out.String(), `"status":409`) {
		t.Fatal(out.String())
	}
}
func TestPanicLogs(t *testing.T) {
	old := slog.Default()
	t.Cleanup(func() { slog.SetDefault(old) })
	var out bytes.Buffer
	slog.SetDefault(logging.New(&out, "json", "info"))
	w := httptest.NewRecorder()
	requestLogging(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { panic("private-payload") })).ServeHTTP(w, httptest.NewRequest("GET", "/", nil))
	if w.Code != 500 || !strings.Contains(out.String(), "http.panic") || strings.Contains(out.String(), "private-payload") {
		t.Fatal(out.String())
	}
}
