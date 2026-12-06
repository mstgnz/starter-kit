// Package clientip resolves the client address of a request. Every caller (rate limits,
// logs) uses this one helper so the rule cannot drift (security.md §8).
package clientip

import (
	"net"
	"net/http"
	"strings"
)

// Resolver reads the client address behind a known number of trusted proxies.
type Resolver struct {
	// TrustedHops is how many proxies in front of the API append to X-Forwarded-For.
	// Zero means the API is reached directly and only RemoteAddr is trusted.
	TrustedHops int
}

// IP returns the client address. With N trusted hops it takes the Nth entry from the
// right of X-Forwarded-For: the leftmost entries are whatever the client sent and are
// never read. When the header is shorter than N it falls back to X-Real-IP, then to
// RemoteAddr.
func (res Resolver) IP(r *http.Request) string {
	if res.TrustedHops > 0 {
		if ip, ok := fromForwardedFor(r.Header.Values("X-Forwarded-For"), res.TrustedHops); ok {
			return ip
		}
		if ip := parseIP(r.Header.Get("X-Real-IP")); ip != "" {
			return ip
		}
	}
	return remoteIP(r.RemoteAddr)
}

func fromForwardedFor(values []string, hops int) (string, bool) {
	var entries []string
	for _, v := range values {
		for part := range strings.SplitSeq(v, ",") {
			entries = append(entries, strings.TrimSpace(part))
		}
	}
	if len(entries) < hops {
		return "", false
	}
	ip := parseIP(entries[len(entries)-hops])
	return ip, ip != ""
}

func remoteIP(addr string) string {
	host, _, err := net.SplitHostPort(addr)
	if err != nil {
		host = addr
	}
	if ip := parseIP(host); ip != "" {
		return ip
	}
	return "unknown"
}

func parseIP(s string) string {
	ip := net.ParseIP(strings.TrimSpace(s))
	if ip == nil {
		return ""
	}
	return ip.String()
}
