package roundtrip

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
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
			expected: 2 * time.Millisecond, // this should be an approximation as jitterBackoff includes randomness
		},
		{
			name:     "Third attempt",
			min:      1 * time.Millisecond,
			max:      10 * time.Millisecond,
			attempt:  3,
			expected: 8 * time.Millisecond, // this should be an approximation as jitterBackoff includes randomness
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
