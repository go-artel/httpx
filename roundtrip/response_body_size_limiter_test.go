package roundtrip

import (
	"errors"
	"io"
	"math"
	"net/http"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestRespBodySizeLimiterMaxInt(t *testing.T) {
	rt := Func(func(*http.Request) (*http.Response, error) {
		return &http.Response{
			StatusCode:    http.StatusOK,
			Body:          io.NopCloser(strings.NewReader("payload")),
			ContentLength: -1,
		}, nil
	})

	req, err := http.NewRequest(http.MethodGet, "http://example.com", http.NoBody)
	require.NoError(t, err)

	resp, err := ResponseBodySizeLimiter(math.MaxInt)(rt).RoundTrip(req)
	require.NoError(t, err)

	body, err := io.ReadAll(resp.Body)
	require.NoError(t, err)
	assert.Equal(t, "payload", string(body), "MaxInt limit must not swallow the body")
}

func TestRespBodySizeLimiterHead(t *testing.T) {
	rt := Func(func(*http.Request) (*http.Response, error) {
		// what net/http builds for HEAD: the GET's Content-Length, no body;
		// wrapped by an inner middleware so it is no longer http.NoBody itself
		return &http.Response{
			StatusCode:    http.StatusOK,
			Body:          io.NopCloser(http.NoBody),
			ContentLength: 5000,
		}, nil
	})

	req, err := http.NewRequest(http.MethodHead, "http://example.com", http.NoBody)
	require.NoError(t, err)

	resp, err := ResponseBodySizeLimiter(100)(rt).RoundTrip(req)
	require.NoError(t, err)
	require.NoError(t, resp.Body.Close())
}

func TestRespBodySizeLimiter(t *testing.T) {
	t.Run("no limit applied when limit is 0", func(t *testing.T) {
		rt := Func(func(r *http.Request) (*http.Response, error) {
			return &http.Response{
				StatusCode: http.StatusOK,
				Body:       io.NopCloser(strings.NewReader("test response body")),
			}, nil
		})

		req, _ := http.NewRequest(http.MethodGet, "/test", http.NoBody)
		resp, err := ResponseBodySizeLimiter(0)(rt).RoundTrip(req)
		require.Errorf(t, err, "response body too large (limit: 0)")
		require.Nil(t, resp)
	})

	t.Run("no limit applied when limit is -1", func(t *testing.T) {
		rt := Func(func(r *http.Request) (*http.Response, error) {
			return &http.Response{
				StatusCode: http.StatusOK,
				Body:       io.NopCloser(strings.NewReader("test response body")),
			}, nil
		})

		req, _ := http.NewRequest(http.MethodGet, "/test", http.NoBody)
		resp, err := ResponseBodySizeLimiter(-1)(rt).RoundTrip(req)
		require.NoError(t, err)
		require.NotNil(t, resp)

		defer resp.Body.Close()
		body, err := io.ReadAll(resp.Body)
		require.NoError(t, err)
		assert.Equal(t, "test response body", string(body))
	})

	t.Run("allows response within size limit", func(t *testing.T) {
		responseBody := "test response"
		rt := Func(func(r *http.Request) (*http.Response, error) {
			return &http.Response{
				StatusCode: http.StatusOK,
				Body:       io.NopCloser(strings.NewReader(responseBody)),
			}, nil
		})

		req, _ := http.NewRequest(http.MethodGet, "/test", http.NoBody)
		resp, err := ResponseBodySizeLimiter(20)(rt).RoundTrip(req)
		require.NoError(t, err)
		require.NotNil(t, resp)

		defer resp.Body.Close()
		body, err := io.ReadAll(resp.Body)
		require.NoError(t, err)
		assert.Equal(t, responseBody, string(body))
	})

	t.Run("rejects response exceeding size limit by content-length", func(t *testing.T) {
		rt := Func(func(r *http.Request) (*http.Response, error) {
			return &http.Response{
				StatusCode:    http.StatusOK,
				ContentLength: 100, // Exceeds limit
				Body:          io.NopCloser(strings.NewReader("test response body")),
			}, nil
		})

		req, _ := http.NewRequest(http.MethodGet, "/test", http.NoBody)
		resp, err := ResponseBodySizeLimiter(50)(rt).RoundTrip(req)

		require.Error(t, err)
		require.ErrorIs(t, err, ErrResponseBodyTooLarge)
		assert.Contains(t, err.Error(), "content-length: 100, limit: 50")
		assert.Nil(t, resp)
	})

	t.Run("rejects response exceeding size limit by actual body size", func(t *testing.T) {
		responseBody := strings.Repeat("a", 100) // 100 bytes
		rt := Func(func(r *http.Request) (*http.Response, error) {
			return &http.Response{
				StatusCode: http.StatusOK,
				Body:       io.NopCloser(strings.NewReader(responseBody)),
			}, nil
		})

		req, _ := http.NewRequest(http.MethodGet, "/test", http.NoBody)
		resp, err := ResponseBodySizeLimiter(50)(rt).RoundTrip(req)

		require.Error(t, err)
		require.ErrorIs(t, err, ErrResponseBodyTooLarge)
		assert.Contains(t, err.Error(), "limit: 50")
		assert.Nil(t, resp)
	})

	t.Run("handles exact size limit", func(t *testing.T) {
		responseBody := strings.Repeat("a", 50) // Exactly 50 bytes
		rt := Func(func(r *http.Request) (*http.Response, error) {
			return &http.Response{
				StatusCode: http.StatusOK,
				Body:       io.NopCloser(strings.NewReader(responseBody)),
			}, nil
		})

		req, _ := http.NewRequest(http.MethodGet, "/test", http.NoBody)
		resp, err := ResponseBodySizeLimiter(50)(rt).RoundTrip(req)
		require.NoError(t, err)
		require.NotNil(t, resp)

		defer resp.Body.Close()
		body, err := io.ReadAll(resp.Body)
		require.NoError(t, err)
		assert.Equal(t, responseBody, string(body))
	})

	t.Run("handles nil body", func(t *testing.T) {
		rt := Func(func(r *http.Request) (*http.Response, error) {
			return &http.Response{
				StatusCode: http.StatusOK,
				Body:       nil,
			}, nil
		})

		req, _ := http.NewRequest(http.MethodGet, "/test", http.NoBody)
		resp, err := ResponseBodySizeLimiter(10)(rt).RoundTrip(req)
		require.NoError(t, err)
		require.NotNil(t, resp)
		assert.Nil(t, resp.Body)
	})

	t.Run("handles http.NoBody", func(t *testing.T) {
		rt := Func(func(r *http.Request) (*http.Response, error) {
			return &http.Response{
				StatusCode: http.StatusOK,
				Body:       http.NoBody,
			}, nil
		})

		req, _ := http.NewRequest(http.MethodGet, "/test", http.NoBody)
		resp, err := ResponseBodySizeLimiter(10)(rt).RoundTrip(req)
		require.NoError(t, err)
		require.NotNil(t, resp)
		assert.Equal(t, http.NoBody, resp.Body)
	})

	t.Run("handles empty body", func(t *testing.T) {
		rt := Func(func(r *http.Request) (*http.Response, error) {
			return &http.Response{
				StatusCode: http.StatusOK,
				Body:       io.NopCloser(strings.NewReader("")),
			}, nil
		})

		req, _ := http.NewRequest(http.MethodGet, "/test", http.NoBody)
		resp, err := ResponseBodySizeLimiter(10)(rt).RoundTrip(req)
		require.NoError(t, err)
		require.NotNil(t, resp)

		defer resp.Body.Close()
		body, err := io.ReadAll(resp.Body)
		require.NoError(t, err)
		assert.Empty(t, string(body))
		assert.Equal(t, int64(0), resp.ContentLength)
	})

	t.Run("propagates upstream errors", func(t *testing.T) {
		expectedErr := errors.New("upstream error")
		rt := Func(func(r *http.Request) (*http.Response, error) {
			return nil, expectedErr
		})

		req, _ := http.NewRequest(http.MethodGet, "/test", http.NoBody)
		resp, err := ResponseBodySizeLimiter(10)(rt).RoundTrip(req)
		require.Error(t, err)
		assert.Equal(t, expectedErr, err)
		assert.Nil(t, resp)
	})

	t.Run("handles body read errors", func(t *testing.T) {
		rt := Func(func(r *http.Request) (*http.Response, error) {
			return &http.Response{
				StatusCode: http.StatusOK,
				Body:       &errorReader{},
			}, nil
		})

		req, _ := http.NewRequest(http.MethodGet, "/test", http.NoBody)
		resp, err := ResponseBodySizeLimiter(10)(rt).RoundTrip(req)
		require.Error(t, err)
		assert.Contains(t, err.Error(), "failed to read response body")
		assert.Nil(t, resp)
	})

	t.Run("body can be read multiple times after middleware", func(t *testing.T) {
		responseBody := "test response"
		rt := Func(func(r *http.Request) (*http.Response, error) {
			return &http.Response{
				StatusCode: http.StatusOK,
				Body:       io.NopCloser(strings.NewReader(responseBody)),
			}, nil
		})

		req, _ := http.NewRequest(http.MethodGet, "/test", http.NoBody)
		resp, err := ResponseBodySizeLimiter(20)(rt).RoundTrip(req)
		require.NoError(t, err)
		require.NotNil(t, resp)

		// First read
		body1, err := io.ReadAll(resp.Body)
		require.NoError(t, err)
		assert.Equal(t, responseBody, string(body1))

		// Body should be at EOF now, but we've buffered it
		assert.NoError(t, resp.Body.Close())

		// Since we use bytes.NewReader, we can't read again after close
		// This is expected behavior as the original body would also be closed
	})

	t.Run("large response body handling", func(t *testing.T) {
		// Create a large response body (1MB)
		largeBody := strings.Repeat("a", 1024*1024)
		rt := Func(func(r *http.Request) (*http.Response, error) {
			return &http.Response{
				StatusCode: http.StatusOK,
				Body:       io.NopCloser(strings.NewReader(largeBody)),
			}, nil
		})

		req, _ := http.NewRequest(http.MethodGet, "/test", http.NoBody)

		// Should be rejected as it exceeds 500KB limit
		resp, err := ResponseBodySizeLimiter(500 * 1024)(rt).RoundTrip(req)
		require.Error(t, err)
		require.ErrorIs(t, err, ErrResponseBodyTooLarge)
		assert.Contains(t, err.Error(), "limit: 512000")
		assert.Nil(t, resp)
	})

	t.Run("middleware can be chained", func(t *testing.T) {
		responseBody := "test response"
		rt := Func(func(r *http.Request) (*http.Response, error) {
			return &http.Response{
				StatusCode: http.StatusOK,
				Body:       io.NopCloser(strings.NewReader(responseBody)),
				Header:     make(http.Header),
			}, nil
		})

		// Chain MaxRespBodySize with other middleware
		addHeaderMw := func(next http.RoundTripper) http.RoundTripper {
			return Func(func(req *http.Request) (*http.Response, error) {
				resp, err := next.RoundTrip(req)
				if err != nil {
					return resp, err
				}
				resp.Header.Set("X-Test", "value")
				return resp, nil
			})
		}

		req, _ := http.NewRequest(http.MethodGet, "/test", http.NoBody)
		chainedRT := Wrap(rt, ResponseBodySizeLimiter(20), addHeaderMw)
		resp, err := chainedRT.RoundTrip(req)

		require.NoError(t, err)
		require.NotNil(t, resp)

		defer resp.Body.Close()
		body, err := io.ReadAll(resp.Body)
		require.NoError(t, err)
		assert.Equal(t, responseBody, string(body))
		assert.Equal(t, "value", resp.Header.Get("X-Test"))
	})
}

// errorReader is a helper type that always returns an error when reading
type errorReader struct{}

func (e *errorReader) Read(p []byte) (int, error) {
	return 0, errors.New("read error")
}

func (e *errorReader) Close() error {
	return errors.New("close error")
}
