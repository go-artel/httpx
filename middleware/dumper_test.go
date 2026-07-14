package middleware

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/go-artel/slogx/logtest"
	"github.com/gorilla/websocket"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestResponseDumper(t *testing.T) {
	normalizeLineEndings := func(s string) string {
		return strings.ReplaceAll(s, "\r\n", "\n")
	}

	t.Run("checks logs", func(t *testing.T) {
		handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("key", "value")
			w.WriteHeader(http.StatusOK)
			w.Write([]byte("my super response"))
		})

		log, rec := logtest.New()

		ts := httptest.NewServer(Wrap(handler, ResponseDumper(8, log)))
		defer ts.Close()

		resp, err := http.Get(ts.URL)
		require.NoError(t, err)
		assert.Equal(t, http.StatusOK, resp.StatusCode)
		body, err := io.ReadAll(resp.Body)
		require.NoError(t, err)
		require.NoError(t, resp.Body.Close())
		assert.Equal(t, "my super response", string(body))
		assert.Equal(t, "value", resp.Header.Get("key"))

		exp := `HTTP/1.1 200 OK
Content-Length: 17
Content-Type: text/plain; charset=utf-8
Key: value

my super... truncated ...`

		require.Equal(t, 1, rec.Len())
		assert.Equal(t, exp, normalizeLineEndings(rec.All()[0].Attrs["response_dump"].(string)))
	})

	t.Run("checks not logging if log level is higher than DEBUG", func(t *testing.T) {
		handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("key", "value")
			w.WriteHeader(http.StatusOK)
			w.Write([]byte("my super response"))
		})

		log, rec := logtest.NewAt(slog.LevelInfo)

		ts := httptest.NewServer(Wrap(handler, ResponseDumper(8, log)))
		defer ts.Close()

		resp, err := http.Get(ts.URL)
		require.NoError(t, err)
		assert.Equal(t, http.StatusOK, resp.StatusCode)
		body, err := io.ReadAll(resp.Body)
		require.NoError(t, err)
		require.NoError(t, resp.Body.Close())
		assert.Equal(t, "my super response", string(body))
		assert.Equal(t, "value", resp.Header.Get("key"))
		require.Equal(t, 0, rec.Len())
	})

	t.Run("checks WARN level if status code >= 4xx", func(t *testing.T) {
		handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("key", "value")
			w.WriteHeader(http.StatusBadRequest)
			w.Write([]byte("my super response"))
		})

		log, rec := logtest.NewAt(slog.LevelInfo)

		ts := httptest.NewServer(Wrap(handler, ResponseDumper(8, log)))
		defer ts.Close()

		resp, err := http.Get(ts.URL)
		require.NoError(t, err)
		assert.Equal(t, http.StatusBadRequest, resp.StatusCode)
		body, err := io.ReadAll(resp.Body)
		require.NoError(t, err)
		require.NoError(t, resp.Body.Close())
		assert.Equal(t, "my super response", string(body))
		assert.Equal(t, "value", resp.Header.Get("key"))

		exp := `HTTP/1.1 400 Bad Request
Content-Length: 17
Content-Type: text/plain; charset=utf-8
Key: value

my super... truncated ...`

		require.Equal(t, 1, rec.Len())
		assert.Equal(t, slog.LevelWarn, rec.All()[0].Level)
		assert.Equal(t, exp, normalizeLineEndings(rec.All()[0].Attrs["response_dump"].(string)))
	})

	t.Run("checks ERROR level if status code >= 500", func(t *testing.T) {
		handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("key", "value")
			w.WriteHeader(http.StatusInternalServerError)
			w.Write([]byte("my super response"))
		})

		log, rec := logtest.NewAt(slog.LevelInfo)

		ts := httptest.NewServer(Wrap(handler, ResponseDumper(8, log)))
		defer ts.Close()

		resp, err := http.Get(ts.URL)
		require.NoError(t, err)
		assert.Equal(t, http.StatusInternalServerError, resp.StatusCode)
		body, err := io.ReadAll(resp.Body)
		require.NoError(t, err)
		require.NoError(t, resp.Body.Close())
		assert.Equal(t, "my super response", string(body))
		assert.Equal(t, "value", resp.Header.Get("key"))

		exp := `HTTP/1.1 500 Internal Server Error
Content-Length: 17
Content-Type: text/plain; charset=utf-8
Key: value

my super... truncated ...`

		require.Equal(t, 1, rec.Len())
		assert.Equal(t, slog.LevelError, rec.All()[0].Level)
		assert.Equal(t, exp, normalizeLineEndings(rec.All()[0].Attrs["response_dump"].(string)))
	})

	t.Run("checks websocket connection", func(t *testing.T) {
		ctx, cancel := context.WithTimeout(t.Context(), 1*time.Second)
		defer cancel()

		handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			c, wsErr := (&websocket.Upgrader{}).Upgrade(w, r, nil)
			assert.NoError(t, wsErr)
			defer c.Close()

			for range 5 {
				mt, message, readErr := c.ReadMessage()
				assert.NoError(t, readErr)
				assert.NoError(t, c.WriteMessage(mt, message))
			}
		})

		log, rec := logtest.New()

		ts := httptest.NewServer(Wrap(handler, ResponseDumper(-1, log)))
		defer ts.Close()

		{ // simulate websocket communication
			tsURL, err := url.Parse(ts.URL)
			require.NoError(t, err)
			tsURL.Scheme = "ws"
			ws, _, err := websocket.DefaultDialer.DialContext(ctx, tsURL.String(), nil)
			require.NoError(t, err)

			// Send message to server, read response and check to see if it's what we expect.
			for range 5 {
				require.NoError(t, ws.WriteMessage(websocket.TextMessage, []byte("hello")))
				_, p, err := ws.ReadMessage()
				require.NoError(t, err)
				require.Equal(t, "hello", string(p))
			}
			require.NoError(t, ws.Close())
		}
		exp := `HTTP/1.1 200 OK
Content-Length: 0

`

		// The hijacked ws response bytes travel over the raw TCP conn, so the
		// client can close before the server goroutine reaches log.LogAttrs.
		// Wait for the entry instead of racing it.
		require.Eventually(t, func() bool { return rec.Len() == 1 }, time.Second, 5*time.Millisecond)
		assert.Equal(t, exp, normalizeLineEndings(rec.All()[0].Attrs["response_dump"].(string)))
	})
}

func TestRequestDumper(t *testing.T) {
	normalizeLineEndings := func(s string) string {
		return strings.ReplaceAll(s, "\r\n", "\n")
	}

	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		assert.Equal(t, "text/plain", r.Header.Get("Content-Type"))
		body, err := io.ReadAll(r.Body)
		assert.NoError(t, err)
		assert.Equal(t, "my super request", string(body))
	})

	log, rec := logtest.New()

	ts := httptest.NewServer(Wrap(handler, RequestDumper(-1, log)))
	defer ts.Close()
	port, _ := strconv.Atoi(strings.Split(ts.URL, ":")[2])

	resp, err := http.Post(ts.URL, "text/plain", strings.NewReader(`my super request`))
	require.NoError(t, err)
	assert.Equal(t, http.StatusOK, resp.StatusCode)
	require.NoError(t, resp.Body.Close())

	exp := fmt.Sprintf(`POST / HTTP/1.1
Host: 127.0.0.1:%d
Accept-Encoding: gzip
Content-Length: 16
Content-Type: text/plain
User-Agent: Go-http-client/1.1

my super request`, port)

	require.Equal(t, 1, rec.Len())
	assert.Equal(t, exp, normalizeLineEndings(nested(rec.All()[0].Attrs, "request_dump").(string)))
}

func nested(obj map[string]any, path string) any {
	pp := strings.Split(path, ".")

	for i, p := range pp {
		if i == len(pp)-1 {
			return obj[p]
		}
		obj = obj[p].(map[string]any)
	}

	return obj
}
