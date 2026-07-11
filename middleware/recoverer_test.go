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
