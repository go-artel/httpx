package middleware

import (
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"

	"github.com/go-artel/httpx"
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

func TestThrottlerBypassesUpgradeRequests(t *testing.T) {
	const limit = 1

	entered := make(chan struct{}, limit)
	release := make(chan struct{})
	t.Cleanup(func() { close(release) })

	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if httpx.IsUpgradeRequest(r) {
			w.WriteHeader(http.StatusSwitchingProtocols)
			return
		}

		entered <- struct{}{}
		<-release
		w.WriteHeader(http.StatusOK)
	})

	throttled := Throttler(limit)(handler)

	// occupy the only slot with a blocked regular request
	go func() {
		throttled.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "/", http.NoBody))
	}()
	<-entered

	// an upgrade request must pass even with the limit exhausted: its handler
	// lives as long as the connection and would starve the capacity otherwise
	req := httptest.NewRequest(http.MethodGet, "/", http.NoBody)
	req.Header.Set("Connection", "Upgrade")
	req.Header.Set("Upgrade", "websocket")

	rec := httptest.NewRecorder()
	throttled.ServeHTTP(rec, req)

	assert.Equal(t, http.StatusSwitchingProtocols, rec.Code, "upgrade request must bypass the throttler limit")
}
