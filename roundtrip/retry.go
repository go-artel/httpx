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

// Retries sets the max number of retries. Negative values are treated as 0 (no retries).
func Retries(value int) RetryOption {
	return func(cfg *retryConfig) {
		cfg.maxRetries = max(value, 0)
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
//
// The caller's request is never modified. When req.GetBody is set (as it is for
// requests created via http.NewRequest with a bytes/strings reader) it is used
// to rewind the body between attempts; otherwise the entire body is buffered in
// memory up front to make it replayable.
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
		return Func(func(req *http.Request) (*http.Response, error) {
			return retryRoundTrip(&cfg, next, req)
		})
	}
}

func retryRoundTrip(cfg *retryConfig, next http.RoundTripper, req *http.Request) (*http.Response, error) {
	// according to RoundTripper spec, we shouldn't modify the origin request
	req = req.Clone(req.Context())

	// make the body replayable across attempts; reuse the caller's GetBody
	// instead of buffering when it is available
	if req.Body != nil && req.GetBody == nil && cfg.maxRetries > 0 {
		if err := bufferReplayableBody(req); err != nil {
			return nil, err
		}
	}

	var (
		resp *http.Response
		err  error
	)

	for attempt := range cfg.maxRetries + 1 {
		// the previous attempt consumed the body; rewind it, otherwise
		// we will get an error "http: ContentLength=X with Body length 0"
		if attempt > 0 && req.GetBody != nil {
			req.Body, err = req.GetBody()
			if err != nil {
				return nil, err
			}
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

		// the response is abandoned in favor of a retry: drain it so the
		// connection can be reused and release the descriptor
		if resp != nil {
			drainBody(resp.Body)
		}

		select {
		case <-time.After(cfg.backoff(cfg.waitTime, cfg.maxWaitTime, attempt)):
			req = req.WithContext(slogx.ContextWithAttrs(req.Context(), slog.Int("retry_attempt", attempt+1)))
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}

	return resp, err
}

// bufferReplayableBody buffers the entire req.Body in memory and installs a
// GetBody that rewinds to it.
func bufferReplayableBody(req *http.Request) error {
	body, err := io.ReadAll(req.Body)
	if err != nil {
		return err
	}

	if err := req.Body.Close(); err != nil {
		return err
	}

	req.Body = io.NopCloser(bytes.NewReader(body))
	req.GetBody = func() (io.ReadCloser, error) { return io.NopCloser(bytes.NewReader(body)), nil }

	return nil
}

// drainBody releases an abandoned response body: draining a bounded amount lets
// the transport reuse the connection, closing frees the descriptor either way.
func drainBody(body io.ReadCloser) {
	const drainLimit = 4 << 10

	_, _ = io.Copy(io.Discard, io.LimitReader(body, drainLimit)) //nolint:errcheck // best-effort release
	_ = body.Close()                                             //nolint:errcheck // best-effort release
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
	ri := int64(center)
	if ri <= 0 {
		return 0
	}

	rndMu.Lock()
	defer rndMu.Unlock()

	jitter := rnd.Int63n(ri)

	return time.Duration(math.Abs(float64(ri + jitter)))
}

func newRnd() *rand.Rand {
	seed := time.Now().UnixNano()
	src := rand.NewSource(seed)

	return rand.New(src) //nolint:gosec // random source is not used for security purposes
}
