package roundtrip

import (
	"context"
	"log/slog"
	"net/http"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"golang.org/x/time/rate"
)

func TestEarlyErrorClosesRequestBody(t *testing.T) {
	// RoundTrip must always close the request body, including on errors: when a
	// middleware fails before handing the request to the next tripper, nothing
	// downstream will get the chance to.
	tests := []struct {
		name      string
		mw        func(http.RoundTripper) http.RoundTripper
		body      *closeTrackingBody
		cancelCtx bool
	}{
		{
			name:      "rate limiter",
			mw:        RateLimiter(rate.NewLimiter(rate.Inf, 1)),
			body:      &closeTrackingBody{r: http.NoBody},
			cancelCtx: true,
		},
		{
			name:      "throttler",
			mw:        Throttler(1),
			body:      &closeTrackingBody{r: http.NoBody},
			cancelCtx: true,
		},
		{
			name: "request logger",
			mw:   RequestLogger(-1, slog.New(slog.DiscardHandler)),
			body: &closeTrackingBody{r: errReader{}},
		},
		{
			name: "request dumper",
			mw:   RequestDumper(-1, slog.New(slog.DiscardHandler)),
			body: &closeTrackingBody{r: errReader{}},
		},
		{
			name: "get body setter",
			mw:   RequestGetBodySetter,
			body: &closeTrackingBody{r: errReader{}},
		},
		{
			name: "retry",
			mw:   Retry(),
			body: &closeTrackingBody{r: errReader{}},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			next := Func(func(*http.Request) (*http.Response, error) {
				t.Fatal("next must not be called")
				return nil, nil
			})

			req, err := http.NewRequest(http.MethodPost, "http://localhost", nil) //nolint:gocritic // body is set below
			require.NoError(t, err)
			req.Body = tt.body

			if tt.cancelCtx {
				ctx, cancel := context.WithCancel(t.Context())
				cancel()
				req = req.WithContext(ctx)
			}

			resp, err := tt.mw(next).RoundTrip(req)
			require.Error(t, err)
			assert.Nil(t, resp)
			assert.True(t, tt.body.closed, "the request body must be closed on the early-error path")
		})
	}
}
