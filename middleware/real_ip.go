package middleware

import (
	"net/http"

	"github.com/go-artel/httpx"
)

// RealIP is a middleware handler that sets the RemoteAddr of the request to
// the real client IP taken from the CF-Connecting-IP, True-Client-IP,
// X-Real-IP or X-Forwarded-For header (in that priority).
//
// These headers are client-controlled unless a trusted proxy overwrites them:
// use this middleware only behind such a proxy, and prefer RealIPFromHeaders
// limited to the header your proxy actually sets — otherwise a spoofed
// higher-priority header wins over the genuine one. Note that RemoteAddr is
// replaced with a bare IP, losing the host:port shape consumers may expect.
func RealIP(next http.Handler) http.Handler {
	return RealIPFromHeaders()(next)
}

// RealIPFromHeaders is like RealIP but trusts only the given headers, in the
// given priority order. Pass exactly the headers your proxy sets, e.g.
// RealIPFromHeaders("X-Real-IP") behind nginx.
func RealIPFromHeaders(headers ...string) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		fn := func(w http.ResponseWriter, r *http.Request) {
			if rip := httpx.ExtractRealIP(r, headers...); rip != "" {
				r.RemoteAddr = rip
			}

			next.ServeHTTP(w, r)
		}

		return http.HandlerFunc(fn)
	}
}
