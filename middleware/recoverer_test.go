package middleware

import (
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/go-artel/slogx/logtest"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestRecoverer(t *testing.T) {
	t.Run("checks recover from panic", func(t *testing.T) {
		handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path == "/failed" {
				panic("oh my!")
			}
			_, err := w.Write([]byte("blah blah"))
			assert.NoError(t, err)
		})

		log, rec := logtest.New()

		ts := httptest.NewServer(Recoverer(log)(handler))
		defer ts.Close()

		resp, err := http.Get(ts.URL + "/failed")
		require.NoError(t, err)
		assert.Equal(t, 500, resp.StatusCode)

		require.Equal(t, 1, rec.Len())
		entry := rec.All()[0]
		assert.Equal(t, "Request panic", entry.Message)
		assert.Equal(t, "/failed", entry.Attrs["url"])
		assert.Contains(t, entry.Attrs["from"], "127.0.0.1")
		assert.Equal(t, "oh my!", entry.Attrs["recover"])
		assert.Contains(t, entry.Attrs["stack"], "middleware.TestRecoverer")

		resp, err = http.Get(ts.URL)
		require.NoError(t, err)
		assert.Equal(t, http.StatusOK, resp.StatusCode)

		defer resp.Body.Close()

		b, err := io.ReadAll(resp.Body)
		require.NoError(t, err)
		assert.Equal(t, "blah blah", string(b))
	})

	t.Run("drops stale Content-Length before writing 500", func(t *testing.T) {
		handler := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("Content-Length", "100")
			w.Header().Set("Content-Encoding", "gzip")
			panic("before body")
		})

		log, _ := logtest.New()
		ts := httptest.NewServer(Recoverer(log)(handler))
		defer ts.Close()

		resp, err := http.Get(ts.URL)
		require.NoError(t, err)
		defer resp.Body.Close()

		assert.Equal(t, http.StatusInternalServerError, resp.StatusCode)
		assert.Empty(t, resp.Header.Get("Content-Encoding"))

		_, err = io.ReadAll(resp.Body)
		require.NoError(t, err, "a stale Content-Length makes the client read hit unexpected EOF")
	})

	t.Run("does not write 500 over an already written response", func(t *testing.T) {
		handler := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			w.WriteHeader(http.StatusOK)
			panic("late panic")
		})

		log, _ := logtest.New()
		counter := &headerCallCounter{ResponseWriter: httptest.NewRecorder()}
		Recoverer(log)(handler).ServeHTTP(counter, httptest.NewRequest(http.MethodGet, "/", http.NoBody))

		assert.Equal(t, []int{http.StatusOK}, counter.calls)
	})

	t.Run("does not write 500 on upgrade requests", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodGet, "/", http.NoBody)
		req.Header.Set("Connection", "Upgrade")
		req.Header.Set("Upgrade", "websocket")

		handler := http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
			panic("ws panic")
		})

		log, rec := logtest.New()
		counter := &headerCallCounter{ResponseWriter: httptest.NewRecorder()}
		Recoverer(log)(handler).ServeHTTP(counter, req)

		assert.Empty(t, counter.calls, "no status must be written for an upgraded connection")
		require.Equal(t, 1, rec.Len())
	})

	t.Run("checks log of aborted request", func(t *testing.T) {
		handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			panic(http.ErrAbortHandler)
		})

		log, rec := logtest.New()

		ts := httptest.NewServer(Recoverer(log)(handler))
		defer ts.Close()

		_, err := http.Get(ts.URL)
		require.ErrorIs(t, err, io.EOF)

		require.Equal(t, 1, rec.Len())
		entry := rec.All()[0]
		assert.Equal(t, "Request aborted", entry.Message)
		assert.Equal(t, "/", entry.Attrs["url"])
		assert.Contains(t, entry.Attrs["from"], "127.0.0.1")
	})
}
