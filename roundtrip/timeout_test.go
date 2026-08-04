package roundtrip

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestTimeout(t *testing.T) {
	tests := []struct {
		name         string
		serverDelay  time.Duration
		timeout      time.Duration
		expectCancel bool
		body         []byte
	}{
		{
			name:         "no timeout",
			serverDelay:  20 * time.Millisecond,
			timeout:      40 * time.Millisecond,
			expectCancel: false,
			body:         []byte("hello"),
		},
		{
			name:         "should timeout",
			serverDelay:  40 * time.Millisecond,
			timeout:      20 * time.Millisecond,
			expectCancel: true,
			body:         []byte("hello"),
		},
		{
			name:         "context not canceled prematurely",
			timeout:      200 * time.Millisecond,
			expectCancel: false,
			body:         []byte(strings.Repeat("hello", 10000)),
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				time.Sleep(tt.serverDelay)
				_, err := w.Write(tt.body)
				assert.NoError(t, err)
			}))
			defer ts.Close()

			client := &http.Client{
				Transport: Timeout(tt.timeout)(http.DefaultTransport),
			}

			resp, err := client.Get(ts.URL)
			if err != nil {
				require.ErrorIs(t, err, context.DeadlineExceeded)
				require.True(t, tt.expectCancel, "expected canceled")

				return
			}

			defer resp.Body.Close()
			require.False(t, tt.expectCancel, "expected not canceled")

			_, err = io.ReadAll(resp.Body)
			require.NoError(t, err, "unexpected error while reading body")
		})
	}
}

func TestTimeoutBodyDoesNotAdvertiseWriter(t *testing.T) {
	next := Func(func(*http.Request) (*http.Response, error) {
		return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader("payload"))}, nil
	})

	req, err := http.NewRequest(http.MethodGet, "http://example.com", http.NoBody)
	require.NoError(t, err)

	resp, err := Timeout(time.Second)(next).RoundTrip(req)
	require.NoError(t, err)

	_, ok := resp.Body.(io.Writer)
	assert.False(t, ok, "a non-writable body must not be widened to io.Writer")

	body, err := io.ReadAll(resp.Body)
	require.NoError(t, err)
	require.NoError(t, resp.Body.Close())
	assert.Equal(t, "payload", string(body))
}

func TestTimeoutBodyKeepsWriter(t *testing.T) {
	rw := &readWriteCloserBody{r: strings.NewReader("payload")}
	next := Func(func(*http.Request) (*http.Response, error) {
		return &http.Response{StatusCode: http.StatusSwitchingProtocols, Body: rw}, nil
	})

	req, err := http.NewRequest(http.MethodGet, "http://example.com", http.NoBody)
	require.NoError(t, err)

	resp, err := Timeout(time.Second)(next).RoundTrip(req)
	require.NoError(t, err)

	w, ok := resp.Body.(io.Writer)
	require.True(t, ok, "a writable body (protocol switch) must stay writable")

	n, err := w.Write([]byte("ping"))
	require.NoError(t, err)
	assert.Equal(t, 4, n)
	assert.Equal(t, "ping", rw.written.String())
}

// readWriteCloserBody imitates the io.ReadWriteCloser body of a protocol-switch
// response.
type readWriteCloserBody struct {
	r       io.Reader
	written strings.Builder
	closed  bool
}

func (b *readWriteCloserBody) Read(p []byte) (int, error) {
	return b.r.Read(p)
}

func (b *readWriteCloserBody) Write(p []byte) (int, error) {
	return b.written.Write(p)
}

func (b *readWriteCloserBody) Close() error {
	b.closed = true

	return nil
}

func TestTimeoutSkipsUpgradeRequests(t *testing.T) {
	var hasDeadline bool
	rt := Func(func(r *http.Request) (*http.Response, error) {
		_, hasDeadline = r.Context().Deadline()
		return &http.Response{StatusCode: http.StatusSwitchingProtocols, Body: http.NoBody}, nil
	})

	req, err := http.NewRequest(http.MethodGet, "http://localhost", http.NoBody)
	require.NoError(t, err)
	req.Header.Set("Connection", "Upgrade")
	req.Header.Set("Upgrade", "websocket")

	resp, err := Timeout(10 * time.Millisecond)(rt).RoundTrip(req)
	require.NoError(t, err)
	defer resp.Body.Close()

	assert.False(t, hasDeadline, "an upgrade request must not get a deadline that would kill the live connection")
}
