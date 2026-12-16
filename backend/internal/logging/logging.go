package logging

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"os"
	"regexp"
	"strings"
	"sync"
)

type contextKey struct{}

var email = regexp.MustCompile(`[A-Za-z0-9.!#$%&'*+/=?^_` + "`" + `{|}~-]+@[A-Za-z0-9.-]+`)
var duplicate = regexp.MustCompile(`Duplicate entry '.*' for key`)

func sanitize(s string) string {
	for _, key := range []string{"ADMIN_PASSWORD", "ADMIN_TOKEN", "TG_BOT_TOKEN", "MYSQL_PASSWORD", "RESEND_API_KEY", "CARD_ENCRYPTION_KEY"} {
		if secret := os.Getenv(key); secret != "" {
			s = strings.ReplaceAll(s, secret, "[REDACTED]")
		}
	}
	s = duplicate.ReplaceAllString(s, "Duplicate entry '[REDACTED]' for key")
	return email.ReplaceAllString(s, "[EMAIL]")
}

// New writes one structured event per line. Sensitive values are never log fields.
func New(out io.Writer, format, level string) *slog.Logger {
	var minimum slog.Level
	if err := minimum.UnmarshalText([]byte(strings.ToUpper(level))); err != nil {
		minimum = slog.LevelInfo
	}
	options := &slog.HandlerOptions{Level: minimum, ReplaceAttr: func(groups []string, a slog.Attr) slog.Attr {
		if a.Value.Kind() == slog.KindString {
			a.Value = slog.StringValue(sanitize(a.Value.String()))
		}
		if err, ok := a.Value.Any().(error); ok {
			a.Value = slog.StringValue(sanitize(fmt.Sprint(err)))
		}
		return a
	}}
	var handler slog.Handler = slog.NewJSONHandler(out, options)
	if format != "json" {
		handler = &consoleHandler{out: out, mu: &sync.Mutex{}, level: minimum, color: consoleColor()}
	}
	return slog.New(handler).With("service", "apply-gc")
}
func Setup() { slog.SetDefault(New(os.Stderr, os.Getenv("LOG_FORMAT"), os.Getenv("LOG_LEVEL"))) }
func WithContext(ctx context.Context, logger *slog.Logger) context.Context {
	return context.WithValue(ctx, contextKey{}, logger)
}
func From(ctx context.Context) *slog.Logger {
	if logger, ok := ctx.Value(contextKey{}).(*slog.Logger); ok {
		return logger
	}
	return slog.Default()
}

// SafeText sanitizes diagnostics before they are returned as errors or logged.
func SafeText(value string) string { return sanitize(value) }
