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
func TestAdminRequiresSession(t *testing.T) {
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

func TestAdminPasswordConfig(t *testing.T) {
	t.Setenv("ADMIN_TOKEN", strings.Repeat("t", 32))
	t.Setenv("ADMIN_PASSWORD", "memorable-password")
	if got, err := adminPassword(); err != nil || got != "memorable-password" {
		t.Fatalf("password config: %q %v", got, err)
	}
	t.Setenv("ADMIN_PASSWORD", "short")
	if _, err := adminPassword(); err == nil {
		t.Fatal("short password accepted via legacy fallback")
	}
	t.Setenv("ADMIN_PASSWORD", "")
	if got, err := adminPassword(); err != nil || got != strings.Repeat("t", 32) {
		t.Fatal("legacy config broken")
	}
	t.Setenv("ADMIN_TOKEN", "")
	if _, err := adminPassword(); err == nil {
		t.Fatal("missing password accepted")
	}
}

func TestAdminEmail(t *testing.T) {
	for input, want := range map[string]string{
		"":                          "suifeng10078@gmail.com",
		"Owner@Example.com":         "owner@example.com",
		"admin":                     "",
		"name@example":              "",
		"Owner <owner@example.com>": "",
	} {
		t.Setenv("ADMIN_USERNAME", input)
		got, err := adminEmail()
		if got != want || (err != nil) != (want == "") {
			t.Fatalf("adminEmail(%q) = %q, %v", input, got, err)
		}
	}
}

func TestAdminAuthentication(t *testing.T) {
	a := &app{adminUsername: "owner@example.com", admin: "password123"}
	post := func(body string) *http.Request {
		r := httptest.NewRequest("POST", "https://example.org/api/admin/login", strings.NewReader(body))
		r.Header.Set("X-GC-Admin", "1")
		return r
	}
	for _, body := range []string{
		`{"username":"other@example.com","password":"password123"}`,
		`{"username":"owner@example.com","password":"wrong"}`,
	} {
		w := httptest.NewRecorder()
		a.login(w, post(body))
		if w.Code != 401 || len(w.Result().Cookies()) != 0 {
			t.Fatal("invalid credentials accepted")
		}
	}
	for _, remember := range []bool{false, true} {
		body := `{"username":"owner@example.com","password":"password123"}`
		if remember {
			body = `{"username":"owner@example.com","password":"password123","remember":true}`
		}
		w := httptest.NewRecorder()
		a.login(w, post(body))
		cookies := w.Result().Cookies()
		if w.Code != 200 || len(cookies) != 1 {
			t.Fatal("login failed")
		}
		c := cookies[0]
		if !c.HttpOnly || !c.Secure || c.SameSite != http.SameSiteStrictMode || (c.MaxAge > 0) != remember {
			t.Fatal("cookie flags")
		}
		r := post("{}")
		r.AddCookie(c)
		check := func(want int) {
			t.Helper()
			w := httptest.NewRecorder()
			a.adminOnly(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(204) })(w, r)
			if w.Code != want {
				t.Fatalf("got %d want %d", w.Code, want)
			}
		}
		check(204)
		r.Header.Del("X-GC-Admin")
		check(403)
		r.Header.Set("X-GC-Admin", "1")
		a.logout(httptest.NewRecorder(), r)
		check(401)
	}
}

func TestAdminGETRateLimit(t *testing.T) {
	h := rateLimit(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(401) }))
	for i := 0; i < 16; i++ {
		r := httptest.NewRequest("GET", "/api/admin/orders", nil)
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		want := 401
		if i == 15 {
			want = 429
		}
		if w.Code != want {
			t.Fatalf("attempt %d: status=%d", i, w.Code)
		}
	}
}

func TestShortOrderID(t *testing.T) {
	for i := 0; i < 100; i++ {
		id, err := newOrderID()
		if err != nil || len(id) != 6 || !validOrderID(id) {
			t.Fatalf("invalid order ID %q: %v", id, err)
		}
	}
	for _, id := range []string{"181ff89c6f833a04a400cc96", "12345678", "abc123", "AB-123", "ABCDE!", "1234567", "123456789", "01234567", "abcd1234", strings.Repeat("z", 24)} {
		if validOrderID(id) {
			t.Fatalf("accepted invalid ID %q", id)
		}
	}
}
