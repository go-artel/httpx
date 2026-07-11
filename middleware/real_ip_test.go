package middleware

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestRealIP(t *testing.T) {
	t.Run("no header", func(t *testing.T) {
		handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			assert.Contains(t, r.RemoteAddr, "127.0.0.1")
		})

		ts := httptest.NewServer(RealIP(handler))
		defer ts.Close()

		resp, err := http.Get(ts.URL)
		require.NoError(t, err)

		assert.Equal(t, http.StatusOK, resp.StatusCode)
		require.NoError(t, resp.Body.Close())
	})

	t.Run("X-Forwarded-For header", func(t *testing.T) {
		handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			assert.Equal(t, "1.2.3.4", r.RemoteAddr)
		})

		ts := httptest.NewServer(RealIP(handler))
		defer ts.Close()

		req, _ := http.NewRequest(http.MethodGet, ts.URL, http.NoBody)
		req.Header.Add("X-Forwarded-For", "1.2.3.4, 2.3.4.5")
		resp, err := http.DefaultClient.Do(req)
		require.NoError(t, err)

		assert.Equal(t, http.StatusOK, resp.StatusCode)
		require.NoError(t, resp.Body.Close())
	})
}
