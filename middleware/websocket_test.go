package middleware

import (
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gorilla/websocket"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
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

	log := slog.New(slog.DiscardHandler)
	handler := Wrap(
		wsHandler,
		Heartbeat("/healthz"),
		Timeout(time.Second*5),
		MeterDefault("route"),
		SpanName("route"),
		Recoverer(log),
		AccessLogger(log),
		Logger(-1, log),
		Dumper(-1, log),
		WriteErrorLogger(log),
		RealIP,
		BodySizeLimiter(100, log),
		Throttler(10),
		Profiler("/debug/pprof"),
		SetHeader("X-Custom-Header", "value"),
		NoCache,
		Tracer(),
		GracefulConnectionUpgrader(t.Context(), nil),
	)

	server := httptest.NewServer(handler)
	defer server.Close()

	wsURL := "ws" + strings.TrimPrefix(server.URL, "http") + "/websocket"

	ws, _, err := websocket.DefaultDialer.Dial(wsURL, nil)
	require.NoError(t, err, "Failed to connect to WebSocket server")
	defer ws.Close()

	messages := []string{
		"Hello, WebSocket!",
		"This is the second message",
	}

	for _, msg := range messages {
		err = ws.WriteMessage(websocket.TextMessage, []byte(msg))
		require.NoError(t, err, "Failed to send message")

		_, response, err := ws.ReadMessage()
		require.NoError(t, err, "Failed to read response")

		expectedResponse := "Received: " + msg
		assert.Equal(t, expectedResponse, string(response), "Unexpected response from server")
	}
}
