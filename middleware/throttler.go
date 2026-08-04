package middleware

import (
	"net/http"

	"github.com/go-artel/httpx"
	"golang.org/x/sync/semaphore"
)

// Throttler middleware checks how many request in-fly and rejects with 503 if exceeded.
// A limit of 0 or less disables throttling entirely. Protocol-upgrade (e.g.
// WebSocket) requests bypass the limit: their handlers live as long as the
// connection and would otherwise permanently consume the capacity.
func Throttler(limit int) func(http.Handler) http.Handler {
	if limit <= 0 {
		return func(next http.Handler) http.Handler { return next }
	}

	sema := semaphore.NewWeighted(int64(limit))
	fn := func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if httpx.IsUpgradeRequest(r) {
				next.ServeHTTP(w, r)
				return
			}

			if !sema.TryAcquire(1) {
				w.WriteHeader(http.StatusServiceUnavailable)
				return
			}
			defer sema.Release(1)

			next.ServeHTTP(w, r)
		})
	}

	return fn
}
