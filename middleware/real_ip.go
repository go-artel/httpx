package middleware

import (
	"net/http"

	"github.com/go-artel/httpx"
)

// RealIP is a middleware handler that sets the RemoteAddr of the request to the real client IP.
func RealIP(next http.Handler) http.Handler {
	fn := func(w http.ResponseWriter, r *http.Request) {
		if rip := httpx.ExtractRealIP(r); rip != "" {
			r.RemoteAddr = rip
		}

		next.ServeHTTP(w, r)
	}

	return http.HandlerFunc(fn)
}
