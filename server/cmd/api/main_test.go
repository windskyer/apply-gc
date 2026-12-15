package main

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"
)

func TestCardEncryption(t *testing.T) {
	b, _ := aes.NewCipher(make([]byte, 32))
	g, _ := cipher.NewGCM(b)
	a := &app{box: g}
	c1, c2 := a.encrypt("SECRET-CODE"), a.encrypt("SECRET-CODE")
	if c1 == c2 {
		t.Fatal("nonce reused")
	}
	s, e := a.decrypt(c1)
	if e != nil || s != "SECRET-CODE" {
		t.Fatal("round trip failed")
	}
	raw := []byte(c1)
	raw[len(raw)/2] ^= 1
	if _, e = a.decrypt(string(raw)); e == nil {
		t.Fatal("tampering accepted")
	}
	if _, e = a.decrypt("bad"); e == nil {
		t.Fatal("invalid ciphertext accepted")
	}
}
func TestCallbackRejectsUntrustedRequests(t *testing.T) {
	a := &app{secret: strings.Repeat("s", 32), chat: "123", admins: map[int64]bool{1: true}}
	for _, tc := range []struct {
		name, body string
		offset     time.Duration
		validSig   bool
	}{{"bad signature", `{}`, 0, false}, {"expired", `{}`, -10 * time.Minute, true}, {"unknown admin", `{"actor":2,"chat_id":"123"}`, 0, true}, {"wrong chat", `{"actor":1,"chat_id":"999"}`, 0, true}} {
		t.Run(tc.name, func(t *testing.T) {
			stamp := strconv.FormatInt(time.Now().Add(tc.offset).Unix(), 10)
			r := httptest.NewRequest("POST", "/internal/telegram/callback", strings.NewReader(tc.body))
			r.Header.Set("X-GC-Timestamp", stamp)
			if tc.validSig {
				m := hmac.New(sha256.New, []byte(a.secret))
				m.Write([]byte(stamp + "." + tc.body))
				r.Header.Set("X-GC-Signature", hex.EncodeToString(m.Sum(nil)))
			}
			w := httptest.NewRecorder()
			a.callback(w, r)
			if w.Code != 403 {
				t.Fatalf("got %d", w.Code)
			}
		})
	}
}
func TestAdminRequiresToken(t *testing.T) {
	a := &app{admin: strings.Repeat("x", 32)}
	w := httptest.NewRecorder()
	a.adminOnly(func(_ http.ResponseWriter, _ *http.Request) { t.Fatal("unauthorized request reached handler") })(w, httptest.NewRequest("GET", "/", nil))
	if w.Code != 401 {
		t.Fatal(w.Code)
	}
}

func TestRateLimit(t *testing.T) {
	h := rateLimit(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(204) }))
	for i := 0; i < 16; i++ {
		r := httptest.NewRequest("POST", "/api/orders", nil)
		r.RemoteAddr = "127.0.0.1:1234"
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		want := 204
		if i == 15 {
			want = 429
		}
		if w.Code != want {
			t.Fatalf("request %d got %d want %d", i, w.Code, want)
		}
	}
}
