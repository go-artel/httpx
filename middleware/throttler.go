package middleware

import (
	"net/http"

	"golang.org/x/sync/semaphore"
)

// Throttler middleware checks how many request in-fly and rejects with 503 if exceeded
func Throttler(limit int) func(http.Handler) http.Handler {
	if limit <= 0 {
		return func(next http.Handler) http.Handler { return next }
	}

	sema := semaphore.NewWeighted(int64(limit))
	fn := func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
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
