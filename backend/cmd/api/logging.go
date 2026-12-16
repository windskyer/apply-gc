package main

import (
	"apply-gc/internal/logging"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"runtime/debug"
	"strings"
	"sync/atomic"
	"time"
)

var requestSequence atomic.Uint64

type responseLog struct {
	http.ResponseWriter
	status, bytes int
}

func (w *responseLog) WriteHeader(status int) {
	if w.status != 0 {
		return
	}
	w.status = status
	w.ResponseWriter.WriteHeader(status)
}
func (w *responseLog) Write(b []byte) (int, error) {
	if w.status == 0 {
		w.WriteHeader(http.StatusOK)
	}
	n, err := w.ResponseWriter.Write(b)
	w.bytes += n
	return n, err
}
func (w *responseLog) Unwrap() http.ResponseWriter { return w.ResponseWriter }

func requestLogging(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		id := fmt.Sprintf("%x-%x", start.UnixNano(), requestSequence.Add(1))
		logger := slog.Default().With("request_id", id)
		r = r.WithContext(logging.WithContext(r.Context(), logger))
		w.Header().Set("X-Request-ID", id)
		recorder := &responseLog{ResponseWriter: w}
		defer func() {
			if recovered := recover(); recovered != nil {
				// Panic values can include payloads or credentials; record the stack only.
				logger.Error("http.panic", "stack", string(debug.Stack()))
				if recorder.status == 0 {
					fail(recorder, 500, "服务异常，请稍后重试")
				}
			}
			if recorder.status == 0 {
				recorder.WriteHeader(200)
			}
			level := slog.LevelInfo
			if recorder.status >= 500 {
				level = slog.LevelError
			} else if recorder.status >= 400 {
				level = slog.LevelWarn
			}
			if r.URL.Path == "/healthz" && recorder.status < 400 {
				level = slog.LevelDebug
			}
			// Route patterns omit query strings and arbitrary user-supplied paths.
			route := r.Pattern
			if route == "" {
				route = "unmatched"
			}
			// Substitute only known order-ID route parameters; never log query strings.
			if id := r.PathValue("id"); route != "unmatched" && id != "" && logOrderID(id) {
				route = strings.ReplaceAll(route, "{id}", id)
			}
			logger.Log(r.Context(), level, "http.request", "method", r.Method, "route", route, "status", recorder.status, "duration_ms", time.Since(start).Milliseconds(), "bytes", recorder.bytes)
		}()
		next.ServeHTTP(recorder, r)
	})
}

func fatal(event string, err error) { slog.Error(event, "error", err); os.Exit(1) }

// Restrict dynamic path logging to a short alphanumeric identifier.
func logOrderID(id string) bool {
	if len(id) == 0 || len(id) > 24 {
		return false
	}
	for _, c := range id {
		if !(c >= '0' && c <= '9') && !(c >= 'a' && c <= 'z') && !(c >= 'A' && c <= 'Z') {
			return false
		}
	}
	return true
}
