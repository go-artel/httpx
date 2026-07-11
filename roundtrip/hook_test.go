package roundtrip

import (
	"bytes"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestRoundTrip(t *testing.T) {
	var beforeCalled, afterCalled bool
	var beforeRequest *http.Request
	var afterResponse *http.Response
	var afterErr error

	hook := &Hook{
		Before: func(req *http.Request) {
			beforeCalled = true
			beforeRequest = req
		},
		After: func(res *http.Response, err error) {
			afterCalled = true
			afterResponse = res
			afterErr = err
		},
	}

	req := httptest.NewRequest(http.MethodGet, "http://example.com/foo", http.NoBody)
	roundTripper := hook.RoundTrip(Func(func(request *http.Request) (*http.Response, error) {
		return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(bytes.NewReader([]byte("OK")))}, nil
	}))
	resp, err := roundTripper.RoundTrip(req)

	require.NoError(t, err)
	assert.True(t, beforeCalled)
	assert.True(t, afterCalled)
	assert.Equal(t, req, beforeRequest)
	assert.Equal(t, resp, afterResponse)
	require.NoError(t, afterErr)
}

func TestHookMerger(t *testing.T) {
	hooks := []Hook{
		{
			Before: func(req *http.Request) {
				req.Header.Set("Before1", "1")
			},
			After: func(resp *http.Response, err error) {
				require.NoError(t, err)
				resp.Header.Set("After1", "1")
			},
		},
		{
			Before: func(req *http.Request) {
				req.Header.Set("Before2", "2")
			},
			After: func(resp *http.Response, err error) {
				require.NoError(t, err)
				resp.Header.Set("After2", "2")
			},
		},
	}

	req := httptest.NewRequest(http.MethodGet, "http://example.com/foo", http.NoBody)
	roundTripper := HookMerger(hooks...)(Func(func(request *http.Request) (*http.Response, error) {
		return &http.Response{
			StatusCode: http.StatusOK,
			Body:       io.NopCloser(bytes.NewReader([]byte("OK"))),
			Header:     make(http.Header),
		}, nil
	}))
	resp, err := roundTripper.RoundTrip(req)

	require.NoError(t, err)
	assert.Equal(t, "1", req.Header.Get("Before1"))
	assert.Equal(t, "1", resp.Header.Get("After1"))
	assert.Equal(t, "2", req.Header.Get("Before2"))
	assert.Equal(t, "2", resp.Header.Get("After2"))
}
