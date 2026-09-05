package middleware

import (
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestTimeout(t *testing.T) {
	t.Run("handler honoring the context gets 504", func(t *testing.T) {
		handler := http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
			<-r.Context().Done()
		})

		counter := &headerCallCounter{ResponseWriter: httptest.NewRecorder()}
		Timeout(10*time.Millisecond)(handler).ServeHTTP(counter, httptest.NewRequest(http.MethodGet, "/", http.NoBody))

		assert.Equal(t, []int{http.StatusGatewayTimeout}, counter.calls)
	})

	t.Run("drops stale Content-Length before writing 504", func(t *testing.T) {
		handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Length", "100")
			<-r.Context().Done()
		})

		ts := httptest.NewServer(Timeout(10 * time.Millisecond)(handler))
		defer ts.Close()

		resp, err := http.Get(ts.URL)
		require.NoError(t, err)
		defer resp.Body.Close()

		assert.Equal(t, http.StatusGatewayTimeout, resp.StatusCode)

		_, err = io.ReadAll(resp.Body)
		require.NoError(t, err, "a stale Content-Length makes the client read hit unexpected EOF")
	})

	t.Run("fast handler passes through", func(t *testing.T) {
		handler := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			w.WriteHeader(http.StatusCreated)
		})

		counter := &headerCallCounter{ResponseWriter: httptest.NewRecorder()}
		Timeout(time.Second)(handler).ServeHTTP(counter, httptest.NewRequest(http.MethodGet, "/", http.NoBody))

		assert.Equal(t, []int{http.StatusCreated}, counter.calls)
	})

	t.Run("slow but successful response is not overwritten", func(t *testing.T) {
		handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			// the deadline fires while the handler is still working
			<-r.Context().Done()
			w.WriteHeader(http.StatusOK)
		})

		counter := &headerCallCounter{ResponseWriter: httptest.NewRecorder()}
		Timeout(10*time.Millisecond)(handler).ServeHTTP(counter, httptest.NewRequest(http.MethodGet, "/", http.NoBody))

		assert.Equal(t, []int{http.StatusOK}, counter.calls, "504 must not be written over an already sent status")
	})

	t.Run("upgrade request passes through without a deadline", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodGet, "/", http.NoBody)
		req.Header.Set("Connection", "Upgrade")
		req.Header.Set("Upgrade", "websocket")

		handler := http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
			_, hasDeadline := r.Context().Deadline()
			assert.False(t, hasDeadline, "an upgraded connection must not get a deadline that would kill it mid-stream")
		})

		counter := &headerCallCounter{ResponseWriter: httptest.NewRecorder()}
		Timeout(10*time.Millisecond)(handler).ServeHTTP(counter, req)

		assert.Empty(t, counter.calls, "no status must be written for an upgraded connection")
	})
}

// headerCallCounter records every WriteHeader call passing through it.
type headerCallCounter struct {
	http.ResponseWriter
	calls []int
}

func (h *headerCallCounter) WriteHeader(code int) {
	h.calls = append(h.calls, code)
	h.ResponseWriter.WriteHeader(code)
}
