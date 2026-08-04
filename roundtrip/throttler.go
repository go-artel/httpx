package roundtrip

import (
	"fmt"
	"net/http"

	"golang.org/x/sync/semaphore"
)

// Throttler function creates a middleware function that limits the number of concurrent requests
// to the provided limit. If limit is less than or equal to 0, the middleware allows all requests.
//
// The slot is released when response headers arrive, not when the body is
// consumed: the limit bounds concurrent header exchanges, while body
// streaming continues past it.
func Throttler(limit int64) func(next http.RoundTripper) http.RoundTripper {
	if limit <= 0 {
		return func(next http.RoundTripper) http.RoundTripper { return next }
	}

	sema := semaphore.NewWeighted(limit)
	fn := func(next http.RoundTripper) http.RoundTripper {
		return Func(func(req *http.Request) (*http.Response, error) {
			if err := sema.Acquire(req.Context(), 1); err != nil {
				closeRequestBody(req)

				return nil, fmt.Errorf("throttler semaphore acquire: %w", err)
			}
			defer sema.Release(1)

			return next.RoundTrip(req)
		})
	}

	return fn
}
