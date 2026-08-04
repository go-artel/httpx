package httpx

import (
	"net"
	"net/http"
	"strings"

	"golang.org/x/net/http/httpguts"
)

// ExtractRealIP returns the client IP address extracted from the request
// headers, in priority order: CF-Connecting-IP, True-Client-IP, X-Real-IP,
// X-Forwarded-For (first entry). A header whose value is not a valid IP is
// skipped in favor of the next one; an empty string is returned when no header
// carries a valid IP.
func ExtractRealIP(req *http.Request) string {
	// https://support.cloudflare.com/hc/en-us/articles/200170786 (CF-Connecting-IP)
	// https://support.cloudflare.com/hc/en-us/articles/206776727-Understanding-the-True-Client-IP-Header
	// http://nginx.org/en/docs/http/ngx_http_realip_module.html (X-Real-IP)
	// https://developer.mozilla.org/en-US/docs/Web/HTTP/Headers/X-Forwarded-For
	candidates := []string{
		req.Header.Get("CF-Connecting-IP"),
		req.Header.Get("True-Client-IP"),
		req.Header.Get("X-Real-IP"),
	}

	if xff := req.Header.Get("X-Forwarded-For"); xff != "" {
		first, _, _ := strings.Cut(xff, ",")
		candidates = append(candidates, strings.TrimSpace(first))
	}

	for _, ip := range candidates {
		if ip != "" && net.ParseIP(ip) != nil {
			return ip
		}
	}

	return ""
}

// IsUpgradeRequest determines if an HTTP request is requesting a protocol upgrade.
// It checks for presence of both "Connection: Upgrade" and a valid "Upgrade" header
// according to the HTTP/1.1 specification (RFC 7230, Section 6.7).
func IsUpgradeRequest(req *http.Request) bool {
	if !httpguts.HeaderValuesContainsToken(req.Header["Connection"], "Upgrade") {
		return false
	}

	upgrade := req.Header.Get("Upgrade")
	if upgrade == "" {
		return false
	}

	// IsASCIIPrint returns whether s is ASCII and printable according to
	// https://tools.ietf.org/html/rfc20#section-4.2.
	isASCIIPrint := func(s string) bool {
		for i := range len(s) {
			if s[i] < ' ' || s[i] > '~' {
				return false
			}
		}

		return true
	}

	return isASCIIPrint(upgrade)
}
