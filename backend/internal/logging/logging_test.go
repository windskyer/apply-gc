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
	if !strings.Contains(out.String(), "level=DEBUG") {
		t.Fatal(out.String())
	}
}

func TestDefaultFormatIsText(t *testing.T) {
	var out bytes.Buffer
	New(&out, "", "").Info("default.format")
	if !strings.Contains(out.String(), "level=INFO") || !strings.Contains(out.String(), "msg=default.format") {
		t.Fatal(out.String())
	}
}
