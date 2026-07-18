package httpx

import (
	"net"
	"net/http"
	"strings"

	"golang.org/x/net/http/httpguts"
)

// ExtractRealIP returns the client IP address extracted from the request
// headers: CF-Connecting-IP, True-Client-IP, X-Real-IP, X-Forwarded-For.
// It returns an empty string when no header carries a valid IP.
func ExtractRealIP(req *http.Request) string {
	var ip string

	if cfcip := req.Header.Get("CF-Connecting-IP"); cfcip != "" {
		// https://support.cloudflare.com/hc/en-us/articles/200170786
		ip = cfcip
	} else if tcip := req.Header.Get("True-Client-IP"); tcip != "" {
		// https://support.cloudflare.com/hc/en-us/articles/206776727-Understanding-the-True-Client-IP-Header
		ip = tcip
	} else if xrip := req.Header.Get("X-Real-IP"); xrip != "" {
		// http://nginx.org/en/docs/http/ngx_http_realip_module.html
		ip = xrip
	} else if xff := req.Header.Get("X-Forwarded-For"); xff != "" {
		// https://developer.mozilla.org/en-US/docs/Web/HTTP/Headers/X-Forwarded-For
		i := strings.Index(xff, ",")
		if i == -1 {
			i = len(xff)
		}

		ip = strings.TrimSpace(xff[:i])
	}

	if ip == "" || net.ParseIP(ip) == nil {
		return ""
	}

	return ip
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
