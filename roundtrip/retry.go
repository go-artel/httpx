package roundtrip

import (
	"io"
	"log/slog"
	"math"
	"math/rand"
	"net/http"
	"sync"
	"time"

	"github.com/go-artel/slogx"

	"github.com/go-artel/httpx/internal/bodybuf"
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
		// maxRetries+1 attempts must not overflow
		cfg.maxRetries = min(max(value, 0), math.MaxInt-1)
	}
}

// RetryWaitTime sets the default wait time to sleep between requests.
func RetryWaitTime(value time.Duration) RetryOption {
	return func(cfg *retryConfig) {
		cfg.waitTime = value
	}
}

// RetryMaxWaitTime sets the max wait time to sleep between requests.
// A non-positive value removes the cap.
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

	if needsReplayableBody(cfg, req) {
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

// needsReplayableBody reports whether the body must be buffered up front to
// survive retries: only when retries are enabled and the caller provided
// neither a GetBody to rewind with nor a body that replays by itself.
// Buffering http.NoBody would flip the request to chunked transfer encoding.
func needsReplayableBody(cfg *retryConfig, req *http.Request) bool {
	return cfg.maxRetries > 0 && req.Body != nil && req.Body != http.NoBody && req.GetBody == nil
}

// bufferReplayableBody buffers the entire req.Body in memory and installs a
// GetBody that rewinds to it; a body already buffered by another httpx round
// tripper is reused without copying. The original body is closed even when
// reading it fails: nothing downstream will get the chance to.
func bufferReplayableBody(req *http.Request) error {
	body, err := bodybuf.ReadAll(req.Body, req.ContentLength, -1)
	if err != nil {
		_ = req.Body.Close() //nolint:errcheck // the read error is the one worth reporting

		return err
	}

	if err := req.Body.Close(); err != nil {
		return err
	}

	req.Body = bodybuf.New(body)
	req.GetBody = func() (io.ReadCloser, error) { return bodybuf.New(body), nil }

	return nil
}

// drainBody releases an abandoned response body: draining up to 4KiB lets the
// transport reuse the connection when the remainder is small, larger bodies
// just get closed; closing frees the descriptor either way.
func drainBody(body io.ReadCloser) {
	const drainLimit = 4 << 10

	if body == nil {
		return
	}

	_, _ = io.Copy(io.Discard, io.LimitReader(body, drainLimit)) //nolint:errcheck // best-effort release
	_ = body.Close()                                             //nolint:errcheck // best-effort release
}

// Return capped exponential backoff with jitter
// http://www.awsarchitectureblog.com/2015/03/backoff.html
func jitterBackoff(minDuration, maxDuration time.Duration, attempt int) time.Duration {
	base := float64(minDuration)

	// attempt+1: with 2^0 the very first draw lands in [min/2, min) and the
	// floor below collapses it to exactly minDuration — no jitter at all
	temp := base * math.Exp2(float64(attempt+1))
	if maxDuration > 0 {
		temp = math.Min(float64(maxDuration), temp)
	}

	ri := time.Duration(temp / 2)
	result := max(randDuration(ri), minDuration)

	// honor the cap even when it is below minDuration, but a non-positive cap
	// means "no cap" rather than "no wait"
	if maxDuration > 0 {
		result = min(result, maxDuration)
	}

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
