package middleware

import (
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
		const limit = 2

		entered := make(chan struct{}, limit+1)
		release := make(chan struct{})

		var once sync.Once

		releaseAll := func() { once.Do(func() { close(release) }) }
		t.Cleanup(releaseAll)

		handler := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			entered <- struct{}{}
			<-release
			w.WriteHeader(http.StatusOK)
		})

		throttled := Throttler(limit)(handler)

		wg := &sync.WaitGroup{}
		codes := make(chan int, limit)

		for range limit {
			wg.Go(func() {
				rec := httptest.NewRecorder()
				throttled.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/", http.NoBody))
				codes <- rec.Code
			})
		}

		// wait until every in-flight request holds a semaphore slot
		for range limit {
			<-entered
		}

		// the limit+1-th request must be shed with 503
		shedCode := make(chan int, 1)
		go func() {
			rec := httptest.NewRecorder()
			throttled.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/", http.NoBody))
			shedCode <- rec.Code
		}()

		select {
		case code := <-shedCode:
			assert.Equal(t, http.StatusServiceUnavailable, code)
		case <-time.After(2 * time.Second):
			t.Error("request over the limit was not shed")
		}

		releaseAll()
		wg.Wait()
		close(codes)

		for code := range codes {
			assert.Equal(t, http.StatusOK, code, "in-flight requests must complete successfully")
		}
	})
}
