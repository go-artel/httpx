package roundtrip

import (
	"net/http"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"golang.org/x/time/rate"
)

func TestRateLimiter(t *testing.T) {
	rt := Func(func(r *http.Request) (*http.Response, error) {
		return nil, nil
	})

	limiter := rate.NewLimiter(rate.Every(30*time.Millisecond), 1)
	req, _ := http.NewRequest(http.MethodGet, "/blah", http.NoBody)

	start := time.Now()
	resp, err := Wrap(rt, RateLimiter(limiter)).RoundTrip(req)
	require.NoError(t, err)
	require.Nil(t, resp)

	resp, err = Wrap(rt, RateLimiter(limiter)).RoundTrip(req)
	require.NoError(t, err)
	require.Nil(t, resp)

	assert.GreaterOrEqual(t, time.Since(start), 30*time.Millisecond)
}
