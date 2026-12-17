package main

import (
	"crypto/hmac"
	"net/http"
	"strings"
	"sync"
	"time"
)

const adminCookie = "gc_admin_session"

type adminSessions struct {
	mu      sync.Mutex
	expires map[string]time.Time
}

func (s *adminSessions) valid(r *http.Request) bool {
	c, err := r.Cookie(adminCookie)
	if err != nil {
		return false
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return time.Now().Before(s.expires[hash(c.Value)])
}

func (s *adminSessions) replace(w http.ResponseWriter, r *http.Request, login, remember bool) {
	c := &http.Cookie{Name: adminCookie, Path: "/api/admin/", HttpOnly: true, SameSite: http.SameSiteStrictMode, Secure: r.TLS != nil || r.Header.Get("X-Forwarded-Proto") == "https", MaxAge: -1}
	s.mu.Lock()
	defer s.mu.Unlock()
	if old, err := r.Cookie(adminCookie); err == nil {
		delete(s.expires, hash(old.Value))
	}
	if login {
		if s.expires == nil {
			s.expires = make(map[string]time.Time)
		}
		now := time.Now()
		for key, until := range s.expires {
			if !now.Before(until) {
				delete(s.expires, key)
			}
		}
		ttl := 8 * time.Hour
		c.MaxAge = 0
		if remember {
			ttl = 7 * 24 * time.Hour
			c.MaxAge = int(ttl.Seconds())
		}
		c.Value = random()
		s.expires[hash(c.Value)] = now.Add(ttl)
	}
	http.SetCookie(w, c)
}

// Require a non-simple header on mutations so cross-origin HTML forms cannot submit them.
func adminRequest(w http.ResponseWriter, r *http.Request) bool {
	if r.Method != "GET" && r.Method != "HEAD" && r.Header.Get("X-GC-Admin") != "1" {
		fail(w, 403, "请求来源无效")
		return false
	}
	return true
}

func (a *app) login(w http.ResponseWriter, r *http.Request) {
	if !adminRequest(w, r) {
		return
	}
	var input struct {
		Username, Password string
		Remember           bool
	}
	if !decode(w, r, &input) {
		return
	}
	userOK := hmac.Equal([]byte(hash(strings.ToLower(strings.TrimSpace(input.Username)))), []byte(hash(a.adminUsername)))
	passwordOK := hmac.Equal([]byte(hash(input.Password)), []byte(hash(a.admin)))
	if a.adminUsername == "" || a.admin == "" || !userOK || !passwordOK {
		fail(w, 401, "管理员邮箱或密码错误")
		return
	}
	a.sessions.replace(w, r, true, input.Remember)
	reply(w, 200, map[string]bool{"authenticated": true})
}

func (a *app) logout(w http.ResponseWriter, r *http.Request) {
	if !adminRequest(w, r) {
		return
	}
	a.sessions.replace(w, r, false, false)
	reply(w, 200, map[string]bool{"authenticated": false})
}

func (a *app) adminOnly(h http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if !adminRequest(w, r) {
			return
		}
		if !a.sessions.valid(r) {
			fail(w, 401, "登录已过期，请重新登录")
			return
		}
		h(w, r)
	}
}
