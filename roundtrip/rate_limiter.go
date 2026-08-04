package roundtrip

import (
	"fmt"
	"net/http"

	"golang.org/x/time/rate"
)

// RateLimiter function wraps an existing http.RoundTripper and adds rate limiting to it.
func RateLimiter(limiter *rate.Limiter) func(http.RoundTripper) http.RoundTripper {
	return func(next http.RoundTripper) http.RoundTripper {
		fn := func(req *http.Request) (*http.Response, error) {
			if err := limiter.Wait(req.Context()); err != nil {
				closeRequestBody(req)

				return nil, fmt.Errorf("rate limiter: %w", err)
			}

			return next.RoundTrip(req)
		}

		return Func(fn)
	}
}
