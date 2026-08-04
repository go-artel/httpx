package httpx

import (
	"net"
	"net/http"
	"net/textproto"
	"strings"

	"golang.org/x/net/http/httpguts"
)

// realIPHeaders is the default header priority for ExtractRealIP.
//
// https://support.cloudflare.com/hc/en-us/articles/200170786 (CF-Connecting-IP)
// https://support.cloudflare.com/hc/en-us/articles/206776727-Understanding-the-True-Client-IP-Header
// http://nginx.org/en/docs/http/ngx_http_realip_module.html (X-Real-IP)
// https://developer.mozilla.org/en-US/docs/Web/HTTP/Headers/X-Forwarded-For
var realIPHeaders = []string{ //nolint:gochecknoglobals // like a constant
	"CF-Connecting-IP",
	"True-Client-IP",
	"X-Real-IP",
	"X-Forwarded-For",
}

// ExtractRealIP returns the client IP address extracted from the request
// headers, in priority order. With no explicit headers the default order is
// CF-Connecting-IP, True-Client-IP, X-Real-IP, X-Forwarded-For (first entry).
// A header whose value is not a valid IP is skipped in favor of the next one;
// an empty string is returned when no header carries a valid IP.
//
// These headers are set by the client unless a trusted proxy overwrites them,
// so the result is only trustworthy behind such a proxy — and only for the
// headers that proxy actually manages: with the default list a spoofed
// higher-priority header (e.g. CF-Connecting-IP when you are not behind
// Cloudflare) wins over the genuine one. Pass exactly the headers your
// infrastructure sets.
func ExtractRealIP(req *http.Request, headers ...string) string {
	if len(headers) == 0 {
		headers = realIPHeaders
	}

	for _, h := range headers {
		ip := req.Header.Get(h)
		if ip == "" {
			continue
		}

		// X-Forwarded-For carries a list; the first entry is the client
		if textproto.CanonicalMIMEHeaderKey(h) == "X-Forwarded-For" {
			first, _, _ := strings.Cut(ip, ",")
			ip = strings.TrimSpace(first)
		}

		if net.ParseIP(ip) != nil {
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
