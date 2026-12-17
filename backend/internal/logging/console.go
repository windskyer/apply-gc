package logging

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"os"
	"strconv"
	"strings"
	"sync"
)

type consoleAttr struct {
	prefix string
	attr   slog.Attr
}
type consoleHandler struct {
	out   io.Writer
	mu    *sync.Mutex
	level slog.Level
	color bool
	attrs []consoleAttr
	group string
}

func (h *consoleHandler) Enabled(_ context.Context, level slog.Level) bool { return level >= h.level }
func (h *consoleHandler) WithAttrs(attrs []slog.Attr) slog.Handler {
	clone := *h
	clone.attrs = append([]consoleAttr(nil), h.attrs...)
	for _, attr := range attrs {
		clone.attrs = append(clone.attrs, consoleAttr{h.group, attr})
	}
	return &clone
}
func (h *consoleHandler) WithGroup(name string) slog.Handler {
	if name == "" {
		return h
	}
	clone := *h
	clone.group += name + "."
	return &clone
}
func consoleColor() bool { return os.Getenv("NO_COLOR") == "" && os.Getenv("LOG_COLOR") != "never" }
func (h *consoleHandler) Handle(_ context.Context, record slog.Record) error {
	fields := map[string]string{}
	keys := []string{}
	var add func(string, slog.Attr)
	add = func(prefix string, a slog.Attr) {
		a.Value = a.Value.Resolve()
		if a.Equal(slog.Attr{}) {
			return
		}
		if a.Value.Kind() == slog.KindGroup {
			if a.Key != "" {
				prefix += a.Key + "."
			}
			for _, child := range a.Value.Group() {
				add(prefix, child)
			}
			return
		}
		key := prefix + a.Key
		if _, exists := fields[key]; !exists {
			keys = append(keys, key)
		}
		fields[key] = sanitize(a.Value.String())
	}
	for _, a := range h.attrs {
		add(a.prefix, a.attr)
	}
	record.Attrs(func(a slog.Attr) bool { add(h.group, a); return true })
	level, color := "INF", "\x1b[32m"
	switch {
	case record.Level >= slog.LevelError:
		level, color = "ERR", "\x1b[31m"
	case record.Level >= slog.LevelWarn:
		level, color = "WRN", "\x1b[33m"
	case record.Level < slog.LevelInfo:
		level, color = "DBG", "\x1b[90m"
	}
	paint := func(value, code string) string {
		if h.color {
			return code + value + "\x1b[0m"
		}
		return value
	}
	topic, message, _ := strings.Cut(sanitize(record.Message), ".")
	if topic == "http" && message == "request" {
		route := strings.TrimPrefix(fields["route"], fields["method"]+" ")
		message = fields["method"] + " " + route + " " + fields["status"] + " " + fields["duration_ms"] + "ms"
		for _, key := range []string{"method", "route", "status", "duration_ms"} {
			delete(fields, key)
		}
	}
	if message == "" {
		message = topic
		topic = "app"
	}
	safe := func(value string) string {
		if strings.ContainsAny(value, "\n\r\t\x1b") {
			return strconv.Quote(value)
		}
		return value
	}
	var line strings.Builder
	fmt.Fprintf(&line, "%s | %s | %s | %s", paint(record.Time.Local().Format("15:04:05.000"), "\x1b[90m"), paint(level, color), paint(fmt.Sprintf("%-10s", safe(topic)), "\x1b[36m"), paint(safe(message), color))
	for _, key := range keys {
		value, exists := fields[key]
		if !exists || key == "service" {
			continue
		}
		if h.level > slog.LevelDebug && (key == "request_id" || key == "bytes") {
			continue
		}
		if strings.ContainsAny(value, " \n\r\t\x1b") {
			value = strconv.Quote(value)
		}
		fmt.Fprintf(&line, " %s%s", paint(safe(key)+"=", "\x1b[90m"), paint(value, "\x1b[96m"))
	}
	line.WriteByte('\n')
	h.mu.Lock()
	defer h.mu.Unlock()
	_, err := io.WriteString(h.out, line.String())
	return err
}
