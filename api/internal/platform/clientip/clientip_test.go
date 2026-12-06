package clientip

import (
	"net/http/httptest"
	"testing"
)

func TestIP(t *testing.T) {
	cases := []struct {
		name   string
		hops   int
		remote string
		xff    []string
		realIP string
		want   string
	}{
		{"direct ignores forwarded headers", 0, "198.51.100.7:4000", []string{"203.0.113.1"}, "203.0.113.2", "198.51.100.7"},
		{"one hop takes the rightmost", 1, "10.0.0.1:1", []string{"6.6.6.6, 203.0.113.9"}, "", "203.0.113.9"},
		{"two hops skip the proxy entry", 2, "10.0.0.1:1", []string{"6.6.6.6, 203.0.113.9, 10.1.1.1"}, "", "203.0.113.9"},
		{"spoofed left entries are never read", 2, "10.0.0.1:1", []string{"1.1.1.1", "2.2.2.2, 203.0.113.9, 10.1.1.1"}, "", "203.0.113.9"},
		{"short header falls back to X-Real-IP", 3, "10.0.0.1:1", []string{"203.0.113.9"}, "203.0.113.4", "203.0.113.4"},
		{"garbage entry falls back to RemoteAddr", 1, "10.0.0.1:1", []string{"not-an-ip"}, "", "10.0.0.1"},
		{"IPv6 RemoteAddr", 0, "[2001:db8::1]:443", nil, "", "2001:db8::1"},
		{"RemoteAddr without a port", 0, "192.0.2.5", nil, "", "192.0.2.5"},
		{"unparsable RemoteAddr", 0, "pipe", nil, "", "unknown"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			r := httptest.NewRequestWithContext(t.Context(), "GET", "/", nil)
			r.RemoteAddr = tc.remote
			for _, v := range tc.xff {
				r.Header.Add("X-Forwarded-For", v)
			}
			if tc.realIP != "" {
				r.Header.Set("X-Real-IP", tc.realIP)
			}
			if got := (Resolver{TrustedHops: tc.hops}).IP(r); got != tc.want {
				t.Fatalf("IP = %q, want %q", got, tc.want)
			}
		})
	}
}
