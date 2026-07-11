package roundtrip

import (
	"net/http"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestWrap(t *testing.T) {
	rt := Func(func(r *http.Request) (*http.Response, error) {
		assert.Equal(t, "/something/1/2", r.URL.Path)
		return nil, nil
	})

	mw1 := func(next http.RoundTripper) http.RoundTripper {
		return Func(func(r *http.Request) (*http.Response, error) {
			r.URL.Path += "/1"
			return next.RoundTrip(r)
		})
	}
	mw2 := func(next http.RoundTripper) http.RoundTripper {
		return Func(func(r *http.Request) (*http.Response, error) {
			r.URL.Path += "/2"
			return next.RoundTrip(r)
		})
	}

	req, _ := http.NewRequest(http.MethodGet, "/something", http.NoBody) //nolint:errcheck // never fails
	resp, err := Wrap(rt, mw1, mw2).RoundTrip(req)
	require.NoError(t, err)
	assert.Nil(t, resp)
}
