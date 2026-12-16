package logging

import (
	"bytes"
	"encoding/json"
	"errors"
	"strings"
	"testing"
)

func TestStructuredLogsRedactSecrets(t *testing.T) {
	t.Setenv("TG_BOT_TOKEN", "private-token")
	var out bytes.Buffer
	logger := New(&out, "json", "info")
	logger.Debug("hidden")
	logger.Error("telegram.failed", "request_id", "req-1", "error", errors.New("private-token buyer@example.com Duplicate entry 'private-card' for key 'fingerprint'"))
	var event map[string]any
	if err := json.Unmarshal(out.Bytes(), &event); err != nil {
		t.Fatal(err)
	}
	if event["level"] != "ERROR" || event["request_id"] != "req-1" {
		t.Fatal(event)
	}
	for _, secret := range []string{"private-token", "buyer@example.com", "private-card", "hidden"} {
		if strings.Contains(out.String(), secret) {
			t.Fatalf("log leaked %s", secret)
		}
	}
}
func TestTextDebugLogs(t *testing.T) {
	var out bytes.Buffer
	New(&out, "text", "debug").Debug("worker.tick")
	if !strings.Contains(out.String(), "DBG") {
		t.Fatal(out.String())
	}
}

func TestDefaultFormatIsText(t *testing.T) {
	var out bytes.Buffer
	New(&out, "", "").Info("default.format")
	if !strings.Contains(out.String(), "INF") || !strings.Contains(out.String(), "format") {
		t.Fatal(out.String())
	}
}

func TestCompactHTTPLog(t *testing.T) {
	t.Setenv("LOG_COLOR", "always")
	t.Setenv("NO_COLOR", "")
	var out bytes.Buffer
	logger := New(&out, "text", "info").With("request_id", "long-request-id")
	logger.Info("http.request", "method", "POST", "route", "POST /api/orders", "status", 201, "duration_ms", 12, "bytes", 1234)
	text := out.String()
	if !strings.Contains(text, "POST /api/orders 201 12ms") || !strings.Contains(text, "\x1b[32m") {
		t.Fatal(text)
	}
	for _, unwanted := range []string{"service=", "request_id=", "long-request-id", "bytes=", "time=", "level="} {
		if strings.Contains(text, unwanted) {
			t.Fatalf("verbose field %s in %s", unwanted, text)
		}
	}
}
func TestConsoleRedactionAndNoColor(t *testing.T) {
	t.Setenv("NO_COLOR", "1")
	t.Setenv("TG_BOT_TOKEN", "private-token")
	var out bytes.Buffer
	logger := New(&out, "text", "debug")
	logger.WithGroup("job").With("order_id", "ABC123").Error("mail.failed", "error", errors.New("private-token buyer@example.com\nsecond line"))
	text := out.String()
	if strings.Contains(text, "\x1b") || strings.Contains(text, "private-token") || strings.Contains(text, "buyer@example.com") || strings.Count(text, "\n") != 1 || !strings.Contains(text, "job.order_id=ABC123") {
		t.Fatal(text)
	}
}
