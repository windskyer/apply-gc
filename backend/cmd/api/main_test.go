package main

import (
	"crypto/aes"
	"crypto/cipher"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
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
