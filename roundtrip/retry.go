package roundtrip

import (
	"bytes"
	"io"
	"log/slog"
	"math"
	"math/rand"
	"net/http"
	"sync"
	"time"

	"github.com/go-artel/slogx"
)

type (
	// RetryOption is to create convenient retry options like wait time, max retries, etc.
	RetryOption func(*retryConfig)

	// retryConfig struct is used to hold retry config.
	retryConfig struct {
		maxRetries     int
		waitTime       time.Duration
		maxWaitTime    time.Duration
		retryCondition func(*http.Response, error) bool
		backoff        func(min, max time.Duration, attempt int) time.Duration //nolint:revive // false positive
	}
)

// Retries sets the max number of retries.
func Retries(value int) RetryOption {
	return func(cfg *retryConfig) {
		cfg.maxRetries = value
	}
}

// RetryWaitTime sets the default wait time to sleep between requests.
func RetryWaitTime(value time.Duration) RetryOption {
	return func(cfg *retryConfig) {
		cfg.waitTime = value
	}
}

// RetryMaxWaitTime sets the max wait time to sleep between requests.
func RetryMaxWaitTime(value time.Duration) RetryOption {
	return func(cfg *retryConfig) {
		cfg.maxWaitTime = value
	}
}

// RetryConditions sets the conditions that will be checked for retry.
func RetryConditions(retryCondition func(*http.Response, error) bool) RetryOption {
	return func(cfg *retryConfig) {
		if retryCondition != nil {
			cfg.retryCondition = retryCondition
		}
	}
}

// RetryBackoff sets the backoff func that will be used for getting wait time between retries.
// attempt=0 - original attempt; attempt>0 - retry attempt;
// By default, is jitter backoff.
//
//nolint:revive // false positive
func RetryBackoff(backoff func(min, max time.Duration, attempt int) time.Duration) RetryOption {
	return func(cfg *retryConfig) {
		if backoff != nil {
			cfg.backoff = backoff
		}
	}
}

// Retry retries with increasing backoff timeout duration up until X amount of retries.
// By default, is 3 attempts (override with option Retries(n)),
// jitter backoff (override with RetryBackoff(fn)),
// wait time between retries is 100ms (override with RetryWaitTime(d)),
// max wait time between retries is 2s (override with RetryMaxWaitTime(d)),
// retry on any error (override with RetryConditions(fn)).
func Retry(opts ...RetryOption) func(http.RoundTripper) http.RoundTripper {
	cfg := retryConfig{
		maxRetries:  3,
		waitTime:    100 * time.Millisecond,
		maxWaitTime: 2000 * time.Millisecond,
		backoff:     jitterBackoff,
		retryCondition: func(_ *http.Response, err error) bool {
			// retry on any error by default
			return err != nil
		},
	}

	for _, o := range opts {
		o(&cfg)
	}

	return func(next http.RoundTripper) http.RoundTripper {
		fn := func(req *http.Request) (*http.Response, error) {
			var (
				resp *http.Response
				body []byte
				err  error
			)

			if req.Body != nil {
				body, err = io.ReadAll(req.Body)
				if err != nil {
					return nil, err
				}

				if err := req.Body.Close(); err != nil {
					return nil, err
				}

				req.Body = io.NopCloser(bytes.NewReader(body))
				req.GetBody = func() (io.ReadCloser, error) { return io.NopCloser(bytes.NewReader(body)), nil }
			}

			for attempt := range cfg.maxRetries + 1 {
				// We need to set origin body after each retry.
				// Because the body maybe consumed after the first request.
				// Otherwise, we will get an error "http: ContentLength=X with Body length 0".
				if attempt > 0 {
					req.Body = io.NopCloser(bytes.NewReader(body))
					req.GetBody = func() (io.ReadCloser, error) { return io.NopCloser(bytes.NewReader(body)), nil }
				}

				resp, err = next.RoundTrip(req)

				// return if context is closed
				ctx := req.Context()
				if ctx.Err() != nil {
					return resp, err
				}

				// checks need to retry
				if !cfg.retryCondition(resp, err) {
					return resp, err
				}

				// don't need to wait when no retries left
				if attempt == cfg.maxRetries {
					return resp, err
				}

				select {
				case <-time.After(cfg.backoff(cfg.waitTime, cfg.maxWaitTime, attempt)):
					req = req.WithContext(slogx.ContextWithAttrs(req.Context(), slog.Int("retry_attempt", attempt+1)))
				case <-ctx.Done():
					return resp, ctx.Err()
				}
			}

			return resp, err
		}

		return Func(fn)
	}
}

// Return capped exponential backoff with jitter
// http://www.awsarchitectureblog.com/2015/03/backoff.html
func jitterBackoff(minDuration, maxDuration time.Duration, attempt int) time.Duration {
	base := float64(minDuration)
	capLevel := float64(maxDuration)

	temp := math.Min(capLevel, base*math.Exp2(float64(attempt)))
	ri := time.Duration(temp / 2)
	result := max(randDuration(ri), minDuration)

	return result
}

var (
	rnd   = newRnd() //nolint:gochecknoglobals // random source for jitter
	rndMu sync.Mutex //nolint:gochecknoglobals // sync access for random source
)

func randDuration(center time.Duration) time.Duration {
	rndMu.Lock()
	defer rndMu.Unlock()

	ri := int64(center)
	jitter := rnd.Int63n(ri)

	return time.Duration(math.Abs(float64(ri + jitter)))
}

func newRnd() *rand.Rand {
	seed := time.Now().UnixNano()
	src := rand.NewSource(seed)

	return rand.New(src) //nolint:gosec // random source is not used for security purposes
}
