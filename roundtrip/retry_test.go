package roundtrip

import (
	"context"
	"errors"
	"io"
	"math"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/go-artel/slogx/logtest"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestRetry(t *testing.T) {
	tests := []struct {
		name        string
		retryOption RetryOption
		waitTime    time.Duration
		cancelAfter time.Duration
		maxRetries  int
		expectCalls int
		expectErr   string
	}{
		{
			name:        "No retries",
			waitTime:    10 * time.Millisecond,
			cancelAfter: time.Second,
			maxRetries:  0,
			expectCalls: 1,
			expectErr:   "always fail",
		},
		{
			name:        "Three retries",
			waitTime:    10 * time.Millisecond,
			cancelAfter: time.Second,
			maxRetries:  3,
			expectCalls: 4,
			expectErr:   "always fail",
		},

		{
			name: "Backoff delay enforced",
			retryOption: RetryBackoff(func(_, _ time.Duration, _ int) time.Duration {
				return 100 * time.Millisecond
			}),
			waitTime:    100 * time.Millisecond,
			cancelAfter: time.Second,
			maxRetries:  5,
			expectCalls: 6, // 1 original attempt + 5 retries
			expectErr:   "always fail",
		},
		{
			name: "Retry stops when condition returns false",
			retryOption: RetryConditions(func(resp *http.Response, err error) bool {
				return false
			}),
			waitTime:    10 * time.Millisecond,
			cancelAfter: time.Second,
			maxRetries:  5,
			expectCalls: 1, // no retry is expected because the retry condition always returns false
			expectErr:   "always fail",
		},
		{
			name:        "Context cancellation handled",
			waitTime:    100 * time.Millisecond,
			cancelAfter: 50 * time.Millisecond, // cancel before any retry can happen
			maxRetries:  5,
			expectCalls: 1,
			expectErr:   "context deadline exceeded",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			callCount := 0
			next := Func(func(req *http.Request) (*http.Response, error) {
				callCount++
				return nil, errors.New("always fail")
			})

			retryOptions := []RetryOption{
				Retries(tt.maxRetries),
				RetryWaitTime(tt.waitTime),
			}

			if tt.retryOption != nil {
				retryOptions = append(retryOptions, tt.retryOption)
			}

			retry := Retry(retryOptions...)(next)

			req, err := http.NewRequest("GET", "http://example.com", http.NoBody)
			require.NoError(t, err)

			ctx, cancel := context.WithTimeout(req.Context(), tt.cancelAfter)
			defer cancel()

			req = req.WithContext(ctx)

			_, err = retry.RoundTrip(req)
			require.Error(t, err)
			assert.Equal(t, tt.expectErr, err.Error())
			assert.Equal(t, tt.expectCalls, callCount)
		})
	}
}

func TestRetryWithReadBody(t *testing.T) {
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		panic(http.ErrAbortHandler)
	}))
	defer ts.Close()

	log, logs := logtest.New()

	tr := Wrap(
		http.DefaultTransport,
		Retry(),
		Logger(-1, log),
	)

	t.Run("check if GetBody is not nil", func(t *testing.T) {
		defer logs.Reset()
		const body = "test"

		req, err := http.NewRequest(http.MethodGet, ts.URL, strings.NewReader(body))
		require.NoError(t, err)
		_, err = tr.RoundTrip(req)
		require.ErrorIs(t, err, io.EOF)

		logEntries := logs.FilterMessage("Sending HTTP request")
		assert.Len(t, logEntries, 4)

		for _, logEntry := range logEntries {
			reqField := logEntry.Attrs["request"].(map[string]any)
			assert.Equal(t, body, reqField["body"].(string))
		}
	})

	t.Run("check if GetBody is nil", func(t *testing.T) {
		defer logs.Reset()
		const body = "test"

		req, err := http.NewRequest(http.MethodGet, ts.URL, strings.NewReader(body))
		require.NoError(t, err)
		req.GetBody = nil
		_, err = tr.RoundTrip(req)
		require.ErrorIs(t, err, io.EOF)

		logEntries := logs.FilterMessage("Sending HTTP request")
		assert.Len(t, logEntries, 4)

		for i, logEntry := range logEntries {
			if i == 0 {
				reqField := logEntry.Attrs["request"].(map[string]any)
				assert.Equal(t, body, reqField["body"].(string))

				continue
			}

			reqField := logEntry.Attrs["request"].(map[string]any)
			assert.Equal(t, body, reqField["body"].(string))
		}
	})

	t.Run("check if Body is nil", func(t *testing.T) {
		defer logs.Reset()

		req, err := http.NewRequest(http.MethodGet, ts.URL, nil) //nolint:gocritic // must use nil body
		require.NoError(t, err)
		_, err = tr.RoundTrip(req)
		require.ErrorIs(t, err, io.EOF)

		logEntries := logs.FilterMessage("Sending HTTP request")
		assert.Len(t, logEntries, 4)

		for _, logEntry := range logEntries {
			reqField := logEntry.Attrs["request"].(map[string]any)
			assert.Empty(t, reqField["body"].(string))
		}
	})
}

func TestRetryEventuallySucceeds(t *testing.T) {
	var (
		bodies    []*trackedBody
		gotBodies []string
	)

	next := Func(func(req *http.Request) (*http.Response, error) {
		payload, err := io.ReadAll(req.Body)
		require.NoError(t, err)

		gotBodies = append(gotBodies, string(payload))

		attempt := len(bodies)
		body := &trackedBody{r: strings.NewReader("attempt " + strconv.Itoa(attempt))}
		bodies = append(bodies, body)

		status := http.StatusInternalServerError
		if attempt == 2 {
			status = http.StatusOK
		}

		return &http.Response{StatusCode: status, Body: body}, nil
	})

	tr := Retry(
		Retries(5),
		RetryWaitTime(time.Millisecond),
		RetryConditions(func(resp *http.Response, err error) bool {
			return err != nil || resp.StatusCode >= http.StatusInternalServerError
		}),
	)(next)

	req, err := http.NewRequest(http.MethodPost, "http://example.com", strings.NewReader("payload"))
	require.NoError(t, err)

	resp, err := tr.RoundTrip(req)
	require.NoError(t, err)
	require.NotNil(t, resp)
	assert.Equal(t, http.StatusOK, resp.StatusCode)
	assert.Equal(t, []string{"payload", "payload", "payload"}, gotBodies,
		"every attempt must see the full request body")

	body, err := io.ReadAll(resp.Body)
	require.NoError(t, err)
	require.NoError(t, resp.Body.Close())
	assert.Equal(t, "attempt 2", string(body))

	require.Len(t, bodies, 3)
	assert.True(t, bodies[0].closed, "abandoned response body must be closed")
	assert.True(t, bodies[1].closed, "abandoned response body must be closed")
}

func TestRetryContextCanceledDuringBackoff(t *testing.T) {
	body := &trackedBody{r: strings.NewReader("try again")}
	next := Func(func(*http.Request) (*http.Response, error) {
		return &http.Response{StatusCode: http.StatusInternalServerError, Body: body}, nil
	})

	tr := Retry(
		Retries(3),
		RetryWaitTime(time.Second),
		RetryMaxWaitTime(time.Second),
		RetryConditions(func(resp *http.Response, err error) bool {
			return err != nil || resp.StatusCode >= http.StatusInternalServerError
		}),
	)(next)

	req, err := http.NewRequest(http.MethodGet, "http://example.com", http.NoBody)
	require.NoError(t, err)

	ctx, cancel := context.WithTimeout(req.Context(), 30*time.Millisecond)
	defer cancel()

	resp, err := tr.RoundTrip(req.WithContext(ctx))
	require.ErrorIs(t, err, context.DeadlineExceeded)
	assert.Nil(t, resp, "roundtripper must not return both a response and an error")
	assert.True(t, body.closed, "abandoned response body must be closed")
}

func TestRetryZeroWaitTimes(t *testing.T) {
	tests := []struct {
		name string
		opt  RetryOption
	}{
		{"zero wait time", RetryWaitTime(0)},
		{"zero max wait time", RetryMaxWaitTime(0)},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			calls := 0
			next := Func(func(*http.Request) (*http.Response, error) {
				calls++
				return nil, errors.New("always fail")
			})

			req, err := http.NewRequest(http.MethodGet, "http://example.com", http.NoBody)
			require.NoError(t, err)

			_, err = Retry(Retries(1), tt.opt)(next).RoundTrip(req)
			require.EqualError(t, err, "always fail")
			assert.Equal(t, 2, calls)
		})
	}
}

func TestRetryNegativeRetries(t *testing.T) {
	calls := 0
	next := Func(func(*http.Request) (*http.Response, error) {
		calls++
		return nil, errors.New("always fail")
	})

	req, err := http.NewRequest(http.MethodGet, "http://example.com", http.NoBody)
	require.NoError(t, err)

	_, err = Retry(Retries(-1))(next).RoundTrip(req)
	require.EqualError(t, err, "always fail")
	assert.Equal(t, 1, calls, "negative retries must still send the request once")
}

func TestRetryDoesNotMutateCallerRequest(t *testing.T) {
	req, err := http.NewRequest(http.MethodPost, "http://example.com", strings.NewReader("payload"))
	require.NoError(t, err)
	req.GetBody = nil // force the buffering path

	origBody := req.Body

	next := Func(func(r *http.Request) (*http.Response, error) {
		if _, err := io.ReadAll(r.Body); err != nil {
			return nil, err
		}

		return nil, errors.New("always fail")
	})

	_, err = Retry(Retries(1), RetryWaitTime(time.Millisecond))(next).RoundTrip(req)
	require.EqualError(t, err, "always fail")

	assert.Equal(t, origBody, req.Body, "Retry must not replace the caller's request body")
	assert.Nil(t, req.GetBody, "Retry must not install GetBody on the caller's request")
}

func TestRetryReusesCallerGetBody(t *testing.T) {
	req, err := http.NewRequest(http.MethodPost, "http://example.com", strings.NewReader("payload"))
	require.NoError(t, err)

	getBodyCalls := 0
	orig := req.GetBody
	req.GetBody = func() (io.ReadCloser, error) {
		getBodyCalls++
		return orig()
	}

	attempts := 0
	next := Func(func(r *http.Request) (*http.Response, error) {
		attempts++

		b, err := io.ReadAll(r.Body)
		require.NoError(t, err)
		assert.Equal(t, "payload", string(b))

		return nil, errors.New("always fail")
	})

	_, err = Retry(Retries(2), RetryWaitTime(time.Millisecond))(next).RoundTrip(req)
	require.EqualError(t, err, "always fail")
	assert.Equal(t, 3, attempts)
	assert.Equal(t, 2, getBodyCalls, "rewinding must go through the caller's GetBody instead of buffering")
}

// trackedBody records whether the response body was closed.
type trackedBody struct {
	r      io.Reader
	closed bool
}

func (b *trackedBody) Read(p []byte) (int, error) {
	return b.r.Read(p)
}

func (b *trackedBody) Close() error {
	b.closed = true

	return nil
}

func TestJitterBackoff(t *testing.T) {
	tests := []struct {
		name     string
		min      time.Duration
		max      time.Duration
		attempt  int
		expected time.Duration
	}{
		{
			name:     "First attempt",
			min:      1 * time.Millisecond,
			max:      10 * time.Millisecond,
			attempt:  1,
			expected: 4 * time.Millisecond, // this should be an approximation as jitterBackoff includes randomness
		},
		{
			name:     "Third attempt",
			min:      1 * time.Millisecond,
			max:      10 * time.Millisecond,
			attempt:  3,
			expected: 10 * time.Millisecond, // this should be an approximation as jitterBackoff includes randomness
		},
		{
			name:     "Attempt exceeding max",
			min:      1 * time.Millisecond,
			max:      10 * time.Millisecond,
			attempt:  10,
			expected: 10 * time.Millisecond, // this should be an approximation as jitterBackoff includes randomness
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			actual := jitterBackoff(tt.min, tt.max, tt.attempt)
			assert.GreaterOrEqual(t, actual, tt.min)
			assert.LessOrEqual(t, actual, tt.expected)
		})
	}
}

func TestRetryNilResponseBody(t *testing.T) {
	// a nonconforming inner tripper (a mock) may return a response without a
	// body; retrying it must not panic in drainBody
	attempts := 0
	rt := Func(func(*http.Request) (*http.Response, error) {
		attempts++
		return &http.Response{StatusCode: http.StatusServiceUnavailable}, nil
	})

	cond := func(resp *http.Response, err error) bool {
		return err != nil || (resp != nil && resp.StatusCode >= 500)
	}

	req, err := http.NewRequest(http.MethodGet, "http://localhost", http.NoBody)
	require.NoError(t, err)

	var resp *http.Response
	require.NotPanics(t, func() {
		resp, err = Retry(
			Retries(2),
			RetryWaitTime(time.Millisecond),
			RetryMaxWaitTime(2*time.Millisecond),
			RetryConditions(cond),
		)(rt).RoundTrip(req)
	})
	require.NoError(t, err)
	assert.Equal(t, http.StatusServiceUnavailable, resp.StatusCode)
	assert.Equal(t, 3, attempts)
}

func TestRetryPreservesNoBody(t *testing.T) {
	// buffering http.NoBody would flip Content-Length: 0 into chunked
	// transfer encoding
	var seenBody io.ReadCloser
	rt := Func(func(r *http.Request) (*http.Response, error) {
		seenBody = r.Body
		return &http.Response{StatusCode: http.StatusOK, Body: http.NoBody}, nil
	})

	req := &http.Request{Method: http.MethodPost, URL: mustParseURL(t, "http://localhost"), Body: http.NoBody}

	resp, err := Retry()(rt).RoundTrip(req)
	require.NoError(t, err)
	defer resp.Body.Close()

	assert.Equal(t, http.NoBody, seenBody, "http.NoBody must reach the transport untouched")
}

func mustParseURL(t *testing.T, raw string) *url.URL {
	t.Helper()

	u, err := url.Parse(raw)
	require.NoError(t, err)

	return u
}

func TestJitterBackoffFirstRetryHasJitter(t *testing.T) {
	seen := make(map[time.Duration]struct{})
	for range 32 {
		seen[jitterBackoff(100*time.Millisecond, 2*time.Second, 0)] = struct{}{}
	}

	assert.Greater(t, len(seen), 1, "the first retry must not always wait exactly minDuration — that is a thundering herd")
}

func TestJitterBackoffNoCapGrows(t *testing.T) {
	for _, maxWait := range []time.Duration{0, -1} {
		seen := make(map[time.Duration]struct{})
		var last time.Duration
		for attempt := range 4 {
			got := jitterBackoff(50*time.Millisecond, maxWait, attempt)
			seen[got] = struct{}{}
			assert.GreaterOrEqual(t, got, 50*time.Millisecond)
			last = got
		}

		assert.Greater(t, last, 100*time.Millisecond, "max=%d must mean no cap, not a constant minDuration", maxWait)
		assert.Greater(t, len(seen), 1, "max=%d must keep the jitter", maxWait)
	}
}

func TestRetryMaxIntRetries(t *testing.T) {
	calls := 0
	next := Func(func(*http.Request) (*http.Response, error) {
		calls++
		return &http.Response{StatusCode: http.StatusOK, Body: http.NoBody}, nil
	})

	req, err := http.NewRequest(http.MethodGet, "http://example.com", http.NoBody)
	require.NoError(t, err)

	resp, err := Retry(Retries(math.MaxInt))(next).RoundTrip(req)
	require.NoError(t, err)
	require.NotNil(t, resp, "maxRetries+1 overflowed and the loop never ran")
	assert.Equal(t, 1, calls)
}

func TestJitterBackoffHonorsMaxBelowMin(t *testing.T) {
	got := jitterBackoff(5*time.Second, time.Second, 0)
	assert.LessOrEqual(t, got, time.Second, "RetryMaxWaitTime must cap the wait even when it is below RetryWaitTime")
}

// closeTrackingBody tracks whether it was closed; reads are delegated.
type closeTrackingBody struct {
	r      io.Reader
	closed bool
}

func (c *closeTrackingBody) Read(p []byte) (int, error) {
	return c.r.Read(p)
}

func (c *closeTrackingBody) Close() error {
	c.closed = true

	return nil
}
