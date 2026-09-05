package middleware

import (
	"fmt"
	"io"
	"log/slog"
	"math"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestSizeLimitMaxInt64(t *testing.T) {
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, err := io.ReadAll(r.Body)
		assert.NoError(t, err, "body read failed")
		_, err = w.Write(body)
		assert.NoError(t, err, "body write failed")
	})

	ts := httptest.NewServer(BodySizeLimiter(math.MaxInt64, slog.New(slog.DiscardHandler))(handler))
	defer ts.Close()

	resp, err := http.Post(ts.URL, "text/plain", strings.NewReader("payload"))
	require.NoError(t, err)

	defer resp.Body.Close()

	require.Equal(t, http.StatusOK, resp.StatusCode)

	body, err := io.ReadAll(resp.Body)
	require.NoError(t, err)
	assert.Equal(t, "payload", string(body), "MaxInt64 limit must not swallow the body")
}

func TestSizeLimitNegativeDisables(t *testing.T) {
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, err := io.ReadAll(r.Body)
		assert.NoError(t, err, "body read failed")
		_, err = w.Write(body)
		assert.NoError(t, err, "body write failed")
	})

	ts := httptest.NewServer(BodySizeLimiter(-1, slog.New(slog.DiscardHandler))(handler))
	defer ts.Close()

	t.Run("bodiless GET", func(t *testing.T) {
		resp, err := http.Get(ts.URL)
		require.NoError(t, err)
		defer resp.Body.Close()

		assert.Equal(t, http.StatusOK, resp.StatusCode)
	})

	t.Run("POST with body", func(t *testing.T) {
		resp, err := http.Post(ts.URL, "text/plain", strings.NewReader("payload"))
		require.NoError(t, err)
		defer resp.Body.Close()

		require.Equal(t, http.StatusOK, resp.StatusCode)

		body, err := io.ReadAll(resp.Body)
		require.NoError(t, err)
		assert.Equal(t, "payload", string(body))
	})
}

func TestSizeLimit(t *testing.T) {
	tbl := []struct {
		method string
		body   string
		code   int
	}{
		{http.MethodGet, "", http.StatusOK},
		{http.MethodPost, "1234567", http.StatusOK},
		{http.MethodPost, "1234567890", http.StatusOK},
		{http.MethodPost, "12345678901", http.StatusRequestEntityTooLarge},
		{http.MethodPost, "1234567", http.StatusOK},
	}

	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, err := io.ReadAll(r.Body)
		assert.NoError(t, err, "body read failed")
		_, err = w.Write(body)
		assert.NoError(t, err, "body write failed")
	})

	ts := httptest.NewServer(BodySizeLimiter(10, slog.New(slog.DiscardHandler))(handler))
	defer ts.Close()

	for i, tt := range tbl {
		for _, wrap := range []bool{false, true} {
			t.Run(fmt.Sprintf("test-%d/%v", i, wrap), func(t *testing.T) {
				client := http.Client{Timeout: 1 * time.Second}
				var reader io.Reader = strings.NewReader(tt.body)

				if wrap {
					reader = io.NopCloser(reader) // to prevent ContentLength setting up
				}
				req, err := http.NewRequest(tt.method, fmt.Sprintf("%s/%d/%v", ts.URL, i, wrap), reader)
				require.NoError(t, err)
				resp, err := client.Do(req)
				require.NoError(t, err)
				require.Equal(t, tt.code, resp.StatusCode)

				if resp.StatusCode != http.StatusRequestEntityTooLarge {
					body, err := io.ReadAll(resp.Body)
					require.NoError(t, err)

					defer resp.Body.Close()
					assert.Equal(t, tt.body, string(body), "body match")
				}
			})
		}
	}
}

func TestSizeLimitNilBody(t *testing.T) {
	called := false
	handler := http.HandlerFunc(func(_ http.ResponseWriter, _ *http.Request) { called = true })

	req := &http.Request{Method: http.MethodGet, URL: &url.URL{Path: "/"}}
	rec := httptest.NewRecorder()

	require.NotPanics(t, func() {
		BodySizeLimiter(10, slog.New(slog.DiscardHandler))(handler).ServeHTTP(rec, req)
	})
	assert.True(t, called, "a nil-body request must reach the handler")
}
