package roundtrip

import (
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/http/httputil"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/go-artel/httpx/middleware"
	"github.com/gorilla/websocket"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"golang.org/x/time/rate"
)

func TestWebSocketConnectionWithAllMiddlewares(t *testing.T) {
	wsHandler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		conn, err := (&websocket.Upgrader{}).Upgrade(w, r, nil)
		assert.NoError(t, err)
		defer conn.Close()

		for range 2 {
			messageType, p, err := conn.ReadMessage()
			assert.NoError(t, err)

			response := "Received: " + string(p)

			err = conn.WriteMessage(messageType, []byte(response))
			assert.NoError(t, err)
		}
	})

	wsServer := httptest.NewServer(wsHandler)
	defer wsServer.Close()

	wsServerURL, err := url.Parse(wsServer.URL)
	require.NoError(t, err, "Failed to get WebSocket server URL")

	log := slog.New(slog.DiscardHandler)
	reverseProxy := httputil.NewSingleHostReverseProxy(wsServerURL)
	reverseProxy.Transport = Wrap(
		http.DefaultTransport,
		Throttler(10),
		RequestGetBodySetter,
		Timeout(time.Second),
		RateLimiter(rate.NewLimiter(rate.Every(time.Second), 1)),
		Logger(1, log),
		Dumper(-1, log),
		Retry(),
		Tracer(),
		ResponseBodySizeLimiter(10000),
	)
	reverseProxyServer := httptest.NewServer(middleware.Wrap(reverseProxy, func(handler http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			io.ReadAll(r.Body)
			r.Body.Close()
			r.GetBody = nil
			handler.ServeHTTP(w, r)
		})
	}))
	defer reverseProxyServer.Close()

	wsURL := "ws" + strings.TrimPrefix(reverseProxyServer.URL, "http") + "/websocket"
	conn, resp, err := websocket.DefaultDialer.Dial(wsURL, nil)
	require.NoError(t, err, "Failed to connect to WebSocket server")
	defer conn.Close()
	defer resp.Body.Close()

	messages := []string{
		"Hello, WebSocket with custom RoundTripper!",
		"This is the second message",
	}

	for _, msg := range messages {
		err = conn.WriteMessage(websocket.TextMessage, []byte(msg))
		require.NoError(t, err, "Failed to send message")

		_, response, err := conn.ReadMessage()
		require.NoError(t, err, "Failed to read response")

		expectedResponse := "Received: " + msg
		assert.Equal(t, expectedResponse, string(response), "Unexpected response from server")
	}
}
