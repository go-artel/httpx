package middleware

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/go-artel/slogx/logtest"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestWriteErrorLogger(t *testing.T) {
	t.Run("no error", func(t *testing.T) {
		log, rec := logtest.New()

		ts := httptest.NewServer(Wrap(http.NotFoundHandler(), WriteErrorLogger(log)))
		defer ts.Close()

		resp, err := http.Get(ts.URL)
		require.NoError(t, err)
		assert.Equal(t, http.StatusNotFound, resp.StatusCode)
		require.NoError(t, resp.Body.Close())

		require.Equal(t, 0, rec.Len())
	})

	t.Run("error", func(t *testing.T) {
		handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Write([]byte("hello world"))
		})

		mdw := func(next http.Handler) http.Handler {
			return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				next.ServeHTTP(&errorResponseWriter{ResponseWriter: w, err: errors.New("blah")}, r)
			})
		}

		log, rec := logtest.New()

		ts := httptest.NewServer(Wrap(handler, mdw, WriteErrorLogger(log)))
		defer ts.Close()

		resp, err := http.Post(ts.URL, "text/plain", strings.NewReader(`my super request`))
		require.NoError(t, err)
		assert.Equal(t, http.StatusOK, resp.StatusCode)
		require.NoError(t, resp.Body.Close())

		require.Equal(t, 1, rec.Len())
		loggedErr, ok := rec.All()[0].Attrs["error"].(error)
		require.True(t, ok)
		assert.EqualError(t, loggedErr, "blah")
	})
}

type errorResponseWriter struct {
	http.ResponseWriter
	err error
}

func (w *errorResponseWriter) Write([]byte) (int, error) {
	return 0, w.err
}
