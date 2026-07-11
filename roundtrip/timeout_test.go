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
