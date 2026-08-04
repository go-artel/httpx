package middleware

import (
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/go-artel/slogx/logtest"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestAccessLogger(t *testing.T) {
	log, rec := logtest.New()

	ts := httptest.NewServer(AccessLogger(log)(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusTeapot)
	})))
	defer ts.Close()

	req, err := http.NewRequest(http.MethodGet, ts.URL+"/foo+bar/a%20b?q=x%26y", http.NoBody)
	require.NoError(t, err)
	req.Header.Set("User-Agent", "test-agent")

	resp, err := ts.Client().Do(req)
	require.NoError(t, err)
	require.NoError(t, resp.Body.Close())
	require.Equal(t, http.StatusTeapot, resp.StatusCode)

	require.Equal(t, 1, rec.Len())
	entry := rec.All()[0]
	assert.Equal(t, "Request processed", entry.Message)
	assert.Equal(t, http.MethodGet, entry.Attrs["method"])
	assert.Equal(t, "/foo+bar/a%20b?q=x%26y", entry.Attrs["url"], "the request URI must be logged verbatim")
	assert.EqualValues(t, http.StatusTeapot, entry.Attrs["status_code"])
	assert.Equal(t, "HTTP/1.1", entry.Attrs["protocol"])
	assert.Equal(t, "test-agent", entry.Attrs["user_agent"])
	assert.Contains(t, entry.Attrs["remote_addr"], "127.0.0.1")
	assert.Contains(t, entry.Attrs, "duration")
}

func TestAccessLoggerPanickingHandlerStillLogged(t *testing.T) {
	log, logs := logtest.New()

	handler := http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
		panic("handler exploded")
	})

	require.Panics(t, func() {
		AccessLogger(log)(handler).ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "/ping", http.NoBody))
	}, "the panic must keep unwinding to Recoverer")

	require.Len(t, logs.All(), 1, "the access line must be emitted despite the panic")
	entry := logs.All()[0]
	assert.Equal(t, slog.LevelError, entry.Level)
	assert.Equal(t, true, entry.Attrs["panicked"])
}
