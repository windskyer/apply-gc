package main

import (
	"fmt"
	"net"
	"net/http"
	"net/netip"
	"strings"
	"sync"
	"time"
)

type bucket struct {
	start time.Time
	count int
}

// Process-local limit. Forwarded client IPs are accepted only from configured peers.
func rateLimit(next http.Handler) http.Handler {
	trusted, err := proxyPrefixes(env("TRUSTED_PROXY_CIDRS"))
	if err != nil {
		panic(err)
	}
	var mu sync.Mutex
	buckets := map[string]bucket{}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if (r.Method != "POST" && !strings.HasPrefix(r.URL.Path, "/api/admin/")) || r.URL.Path == "/internal/telegram/callback" {
			next.ServeHTTP(w, r)
			return
		}
		ip := clientIP(r, trusted)
		key := ip + ":" + r.URL.Path
		now := time.Now()
		mu.Lock()
		if len(buckets) > 10000 {
			for k, v := range buckets {
				if now.Sub(v.start) > time.Minute {
					delete(buckets, k)
				}
			}
		}
		b := buckets[key]
		if now.Sub(b.start) >= time.Minute {
			b = bucket{start: now}
		}
		b.count++
		buckets[key] = b
		mu.Unlock()
		if b.count > 15 {
			w.Header().Set("Retry-After", "60")
			fail(w, 429, "操作过于频繁，请稍后重试")
			return
		}
		next.ServeHTTP(w, r)
	})
}

func proxyPrefixes(value string) ([]netip.Prefix, error) {
	out := []netip.Prefix{}
	for _, part := range strings.Split(value, ",") {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}
		p, e := netip.ParsePrefix(part)
		if e != nil {
			return nil, fmt.Errorf("invalid TRUSTED_PROXY_CIDRS: %w", e)
		}
		out = append(out, p)
	}
	return out, nil
}
func clientIP(r *http.Request, trusted []netip.Prefix) string {
	peer, _, e := net.SplitHostPort(r.RemoteAddr)
	if e != nil {
		return r.RemoteAddr
	}
	ip, e := netip.ParseAddr(peer)
	if e != nil {
		return peer
	}
	for _, p := range trusted {
		if p.Contains(ip.Unmap()) {
			forwarded, e := netip.ParseAddr(strings.TrimSpace(r.Header.Get("X-Real-IP")))
			if e == nil {
				return forwarded.Unmap().String()
			}
			break
		}
	}
	return ip.Unmap().String()
}
