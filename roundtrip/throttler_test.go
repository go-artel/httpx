package roundtrip

import (
	"context"
	"net/http"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestThrottler(t *testing.T) {
	t.Run("Throttling with different limits", func(t *testing.T) {
		mockRoundTripper := Func(func(req *http.Request) (*http.Response, error) {
			return &http.Response{
				StatusCode: http.StatusOK,
				Body:       http.NoBody,
			}, nil
		})

		tests := []struct {
			name          string
			limit         int64
			requestCount  int
			expectedError bool
		}{
			{"NoThrottling", 0, 10, false},
			{"WithThrottlingAllowing1", 1, 10, false},
			{"WithThrottlingAllowing5", 5, 10, false},
		}

		for _, tt := range tests {
			t.Run(tt.name, func(t *testing.T) {
				throttledTransport := Throttler(tt.limit)(mockRoundTripper)

				ctx, cancel := context.WithTimeout(t.Context(), 2*time.Second)
				defer cancel()

				var wg sync.WaitGroup
				var errs []error
				var mu sync.Mutex

				for range tt.requestCount {
					wg.Go(func() {
						req, _ := http.NewRequestWithContext(ctx, "GET", "http://example.com", http.NoBody)

						_, err := throttledTransport.RoundTrip(req)
						if err != nil {
							mu.Lock()
							errs = append(errs, err)
							mu.Unlock()
						}
					})
				}

				wg.Wait()

				if tt.expectedError {
					require.NotEmpty(t, errs, "expected at least one error, got none")
				} else {
					for _, err := range errs {
						assert.NoError(t, err, "expected no errors, got: %v", err)
					}
				}
			})
		}
	})

	t.Run("Throttling with request timeouts", func(t *testing.T) {
		slowRoundTripper := Func(func(req *http.Request) (*http.Response, error) {
			time.Sleep(100 * time.Millisecond)

			return &http.Response{
				StatusCode: http.StatusOK,
				Body:       http.NoBody,
			}, nil
		})

		tests := []struct {
			name           string
			limit          int64
			requestCount   int
			requestTimeout time.Duration
		}{
			// Test case where requests are expected to timeout due to throttling
			{"TimeoutDueToThrottling", 1, 2, 50 * time.Millisecond},
		}

		for _, tt := range tests {
			t.Run(tt.name, func(t *testing.T) {
				throttledTransport := Throttler(tt.limit)(slowRoundTripper)

				var wg sync.WaitGroup
				var errs []error
				var mu sync.Mutex

				for range tt.requestCount {
					wg.Go(func() {
						ctx, cancel := context.WithTimeout(t.Context(), tt.requestTimeout)
						defer cancel()

						req, _ := http.NewRequestWithContext(ctx, http.MethodGet, "/", http.NoBody)

						_, err := throttledTransport.RoundTrip(req)
						if err != nil {
							mu.Lock()
							errs = append(errs, err)
							mu.Unlock()
						}
					})
				}

				wg.Wait()

				require.NotEmpty(t, errs, "expected at least one error due to timeout, got none")

				for _, err := range errs {
					assert.Contains(t, err.Error(), "throttler", "expected context deadline exceeded error from throttler mw")
				}
			})
		}
	})

	t.Run("Round tripper panics but semaphore is released anyways", func(t *testing.T) {
		rt := Func(func(r *http.Request) (*http.Response, error) {
			if r.URL.Path == "/panic" {
				panic("round tripper panic")
			}

			return &http.Response{StatusCode: http.StatusOK}, nil
		})

		throttledTransport := Throttler(1)(rt)

		r, _ := http.NewRequest("GET", "http://example.com/panic", http.NoBody)

		require.Panics(t, func() { _, _ = throttledTransport.RoundTrip(r) }, "expected panic")

		ctx, cancel := context.WithTimeout(t.Context(), 20*time.Millisecond)
		defer cancel()

		req, _ := http.NewRequestWithContext(ctx, "GET", "http://example.com/ok", http.NoBody)
		_, err := throttledTransport.RoundTrip(req)
		require.NoError(t, err)
	})

	t.Run("Request context deadline exceeded while waiting acquire a semaphore", func(t *testing.T) {
		startedCh := make(chan struct{}, 1)
		longRunningTransport := Func(func(req *http.Request) (*http.Response, error) {
			startedCh <- struct{}{}

			time.Sleep(300 * time.Millisecond)

			return &http.Response{StatusCode: http.StatusOK, Body: http.NoBody}, nil
		})

		throttledTransport := Throttler(1)(longRunningTransport) // limit is 1

		client := &http.Client{
			Transport: throttledTransport,
			Timeout:   2 * time.Second,
		}

		wg := sync.WaitGroup{}
		wg.Add(1)

		req, _ := http.NewRequest("GET", "/long", http.NoBody)

		go func() {
			defer wg.Done()

			resp, err := client.Do(req)
			if !assert.NoError(t, err) {
				return
			}

			assert.Equal(t, http.StatusOK, resp.StatusCode)
		}()

		ctx, cancel := context.WithTimeout(t.Context(), 50*time.Millisecond)
		defer cancel()

		r, _ := http.NewRequestWithContext(ctx, "GET", "/timeout", http.NoBody)

		<-startedCh // wait for the long-running request to start

		_, err := client.Do(r)
		require.ErrorIs(t, err, context.DeadlineExceeded)

		wg.Wait()
	})
}
