package middleware

import (
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestProfiler(t *testing.T) {
	t.Run("as middleware", func(t *testing.T) {
		var called bool
		handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			assert.Equal(t, "/debug/", r.URL.Path)
			called = true
		})

		ts := httptest.NewServer(Profiler("/debug/pprof")(handler))
		defer ts.Close()

		resp, err := http.Get(ts.URL + "/debug/pprof/")
		require.NoError(t, err)
		assert.Equal(t, http.StatusOK, resp.StatusCode)

		defer resp.Body.Close()

		body, err := io.ReadAll(resp.Body)
		require.NoError(t, err)
		assert.Contains(t, string(body), "Types of profiles available")

		resp, err = http.Get(ts.URL + "/debug/")
		require.NoError(t, err)
		assert.Equal(t, http.StatusOK, resp.StatusCode)
		assert.True(t, called)
	})

	t.Run("as handler", func(t *testing.T) {
		mux := http.NewServeMux()
		mux.Handle("/debug/pprof/", Profiler("/debug/pprof/")(http.NotFoundHandler()))
		ts := httptest.NewServer(mux)

		defer ts.Close()

		resp, err := http.Get(ts.URL + "/debug/pprof/")
		require.NoError(t, err)
		assert.Equal(t, http.StatusOK, resp.StatusCode)

		defer resp.Body.Close()

		body, err := io.ReadAll(resp.Body)
		require.NoError(t, err)
		assert.Contains(t, string(body), "Types of profiles available")

		resp, err = http.Get(ts.URL + "/debug/")
		require.NoError(t, err)
		assert.Equal(t, http.StatusNotFound, resp.StatusCode)
	})
}
