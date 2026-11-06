package config

import (
	"net"
	"net/http"
	"net/url"
	"os"
	"strings"
)

// Explicit bearer clients are checked by authentication, not by ambient-cookie
// CSRF rules. Cookie mutations and legacy side-effecting EventSource URLs need
// browser origin proof even though those legacy streams use GET.
func RequestNeedsOriginProof(r *http.Request) bool {
	switch r.Method {
	case http.MethodGet, http.MethodHead, http.MethodOptions:
	default:
		return true
	}
	if r.Method != http.MethodGet {
		return false
	}
	p := strings.TrimPrefix(r.URL.Path, "/api")
	if p == "/images/pull/progress" {
		return true
	}
	return (strings.HasPrefix(p, "/containers/") && strings.HasSuffix(p, "/update/events")) ||
		(strings.HasPrefix(p, "/compose/") && (strings.HasSuffix(p, "/start/events") ||
			strings.HasSuffix(p, "/build/events") || strings.HasSuffix(p, "/update/events") ||
			strings.HasSuffix(p, "/stop/events") || strings.HasSuffix(p, "/restart/events")))
}

func EffectiveRequestScheme(r *http.Request) string {
	if r.TLS != nil {
		return "https"
	}
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	ip := net.ParseIP(host)
	trusted := false
	if err == nil && ip != nil {
		configured := strings.TrimSpace(os.Getenv("TRUSTED_PROXIES"))
		if configured == "" {
			trusted = ip.IsLoopback()
		} else {
			for _, entry := range strings.Split(configured, ",") {
				entry = strings.TrimSpace(entry)
				if candidate := net.ParseIP(entry); candidate != nil && candidate.Equal(ip) {
					trusted = true
					break
				}
				if _, subnet, e := net.ParseCIDR(entry); e == nil && subnet.Contains(ip) {
					trusted = true
					break
				}
			}
		}
	}
	if trusted && strings.EqualFold(strings.TrimSpace(r.Header.Get("X-Forwarded-Proto")), "https") {
		return "https"
	}
	return "http"
}

func canonicalHTTPOrigin(raw string) (string, bool) {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || u.User != nil || u.Hostname() == "" || u.RawQuery != "" || u.Fragment != "" || (u.Path != "" && u.Path != "/") {
		return "", false
	}
	scheme := strings.ToLower(u.Scheme)
	if scheme != "http" && scheme != "https" {
		return "", false
	}
	port := u.Port()
	if port == "" {
		if scheme == "https" {
			port = "443"
		} else {
			port = "80"
		}
	}
	return scheme + "://" + net.JoinHostPort(strings.ToLower(u.Hostname()), port), true
}

func exactRequestOrigin(r *http.Request, raw string, allowed []string) bool {
	origin, ok := canonicalHTTPOrigin(raw)
	if !ok {
		return false
	}
	own, valid := canonicalHTTPOrigin(EffectiveRequestScheme(r) + "://" + r.Host)
	if valid && origin == own {
		return true
	}
	for _, candidate := range allowed {
		// Broad CORS compatibility settings cannot authorize command execution.
		if strings.Contains(candidate, "*") {
			continue
		}
		if trusted, ok := canonicalHTTPOrigin(candidate); ok && trusted == origin {
			return true
		}
	}
	return false
}

func TrustedRequestOrigin(r *http.Request, allowed []string) bool {
	if origin := r.Header.Get("Origin"); origin != "" {
		return exactRequestOrigin(r, origin, allowed)
	}
	if referer := r.Referer(); referer != "" {
		u, err := url.Parse(referer)
		if err != nil || u.User != nil {
			return false
		}
		return exactRequestOrigin(r, u.Scheme+"://"+u.Host, allowed)
	}
	// This is a forbidden browser request header; same-site is NOT same-origin.
	return r.Header.Get("Sec-Fetch-Site") == "same-origin"
}

func TrustedWebSocketOrigin(r *http.Request, allowed []string) bool {
	if origin := r.Header.Get("Origin"); origin != "" {
		return exactRequestOrigin(r, origin, allowed)
	}
	// CLI/non-browser clients can send explicit credentials. A cookie alone is
	// not sufficient to waive the browser origin boundary.
	return strings.TrimSpace(r.Header.Get("Authorization")) != ""
}
