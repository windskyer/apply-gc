package main

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestTrustedProxyIP(t *testing.T) {
	prefixes, e := proxyPrefixes("127.0.0.1/32, ::1/128")
	if e != nil {
		t.Fatal(e)
	}
	for _, tc := range []struct{ peer, forwarded, want string }{{"127.0.0.1:80", "203.0.113.1", "203.0.113.1"}, {"[::1]:80", "203.0.113.2", "203.0.113.2"}, {"198.51.100.1:80", "203.0.113.1", "198.51.100.1"}, {"127.0.0.1:80", "invalid", "127.0.0.1"}} {
		r := httptest.NewRequest("POST", "/", nil)
		r.RemoteAddr = tc.peer
		r.Header.Set("X-Real-IP", tc.forwarded)
		if got := clientIP(r, prefixes); got != tc.want {
			t.Fatalf("got %s want %s", got, tc.want)
		}
	}
	if _, e = proxyPrefixes("invalid"); e == nil {
		t.Fatal("invalid CIDR accepted")
	}
}
func TestHealthProbe(t *testing.T) {
	for _, status := range []int{200, 503, 302} {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path != "/healthz" {
				t.Error("wrong health path")
			}
			w.WriteHeader(status)
		}))
		e := probeHealth(strings.TrimPrefix(srv.URL, "http://"))
		srv.Close()
		if (e == nil) != (status == 200) {
			t.Fatalf("status %d: %v", status, e)
		}
	}
}
