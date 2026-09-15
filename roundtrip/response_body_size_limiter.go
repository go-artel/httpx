package roundtrip

import (
	"errors"
	"fmt"
	"math"
	"net/http"

	"github.com/go-artel/httpx"
	"github.com/go-artel/httpx/internal/bodybuf"
)

// ErrResponseBodyTooLarge is returned when the response body exceeds the maximum allowed size.
var ErrResponseBodyTooLarge = errors.New("response body too large")

// ResponseBodySizeLimiter creates a middleware that limits the size of response bodies.
// If limit is -1, no limit is applied (unlimited).
// If limit is greater or equal than 0, responses larger than this size will
// return ErrResponseBodyTooLarge.
//
// The middleware reads the entire response body into memory to check its size,
// so it should be used with caution for large response bodies. The buffered
// body is recognised by the other httpx round trippers, so a logger or dumper
// wrapping the limiter reuses it instead of reading it again.
func ResponseBodySizeLimiter(limit int) func(http.RoundTripper) http.RoundTripper {
	return func(next http.RoundTripper) http.RoundTripper {
		fn := func(req *http.Request) (*http.Response, error) {
			resp, err := next.RoundTrip(req)
			if err != nil {
				return resp, err
			}

			// for HEAD net/http reports the Content-Length a GET would return
			// while the body is empty; an inner middleware may have wrapped
			// http.NoBody, so the method has to be checked explicitly
			if limit < 0 || req.Method == http.MethodHead || resp.Body == nil || resp.Body == http.NoBody ||
				httpx.IsUpgradeRequest(req) {
				return resp, nil
			}

			// Check Content-Length header first if available
			if resp.ContentLength > int64(limit) {
				if err := resp.Body.Close(); err != nil {
					return nil, fmt.Errorf("%w (content-length: %d, limit: %d, close error: %w)",
						ErrResponseBodyTooLarge, resp.ContentLength, limit, err)
				}

				return nil, fmt.Errorf("%w (content-length: %d, limit: %d)",
					ErrResponseBodyTooLarge, resp.ContentLength, limit)
			}

			readLimit := int64(limit) + 1
			if readLimit < 0 { // limit+1 overflowed
				readLimit = math.MaxInt64
			}

			bodyBytes, readErr := bodybuf.ReadAll(resp.Body, resp.ContentLength, readLimit)
			if readErr != nil {
				readErr = fmt.Errorf("failed to read response body: %w", readErr)
			}

			closeErr := resp.Body.Close()
			if closeErr != nil {
				closeErr = fmt.Errorf("failed to close response body: %w", closeErr)
			}

			if err := errors.Join(readErr, closeErr); err != nil {
				return nil, err
			}

			if len(bodyBytes) > limit {
				return nil, fmt.Errorf("%w (limit: %d)", ErrResponseBodyTooLarge, limit)
			}

			resp.Body = bodybuf.New(bodyBytes)

			return resp, nil
		}

		return Func(fn)
	}
}
