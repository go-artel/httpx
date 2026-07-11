package middleware

import (
	"math/rand"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestThrottler(t *testing.T) {
	t.Run("throttler with 0 limit: no throttling", func(t *testing.T) {
		handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			_, err := w.Write([]byte("test"))
			assert.NoError(t, err)
		})

		ts := httptest.NewServer(Throttler(0)(handler))
		defer ts.Close()

		resp, err := http.Get(ts.URL)
		require.NoError(t, err)
		defer resp.Body.Close()

		assert.Equal(t, http.StatusOK, resp.StatusCode)
	})

	t.Run("allows requests under limit", func(t *testing.T) {
		handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			time.Sleep(20 * time.Millisecond)
			w.WriteHeader(http.StatusOK)
		})

		throttler := Throttler(5)
		throttledHandler := throttler(handler)

		wg := &sync.WaitGroup{}
		for range 5 {
			wg.Go(func() {
				req := httptest.NewRequest("GET", "http://example.com/foo", http.NoBody)
				w := httptest.NewRecorder()
				throttledHandler.ServeHTTP(w, req)
				assert.Equal(t, http.StatusOK, w.Code)
			})
		}
		wg.Wait()
	})

	t.Run("rejects requests over limit", func(t *testing.T) {
		limit := 2
		throttler := Throttler(limit)
		testHandler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			n := rand.Intn(5) + 1
			time.Sleep(time.Duration(n) * time.Millisecond)
			w.WriteHeader(http.StatusOK)
		})

		wrappedHandler := throttler(testHandler)

		server := httptest.NewServer(wrappedHandler)
		defer server.Close()

		totalRequests := 10

		wg := sync.WaitGroup{}
		wg.Add(totalRequests)

		statusCodes := make(chan int, totalRequests)

		for range totalRequests {
			go func() {
				defer wg.Done()
				resp, err := http.Get(server.URL)
				assert.NoError(t, err)

				defer func() { _ = resp.Body.Close() }()

				statusCodes <- resp.StatusCode
			}()
		}

		wg.Wait()
		close(statusCodes)

		var successCount, errorCount int

		for statusCode := range statusCodes {
			if statusCode == http.StatusOK {
				successCount++
				continue
			}

			if statusCode == http.StatusServiceUnavailable {
				errorCount++
			}
		}

		assert.GreaterOrEqual(t, successCount, limit, "Expected successful requests to match limit")
		assert.LessOrEqual(t, errorCount, totalRequests-limit, "Expected failed requests to be the total minus the limit")
	})
}
