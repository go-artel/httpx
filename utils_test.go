package httpx

import (
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestExtractRealIP(t *testing.T) {
	t.Run("no header", func(t *testing.T) {
		req, _ := http.NewRequest(http.MethodGet, "http://localhost", http.NoBody)
		assert.Empty(t, ExtractRealIP(req))
	})

	t.Run("X-Forwarded-For header", func(t *testing.T) {
		req, _ := http.NewRequest(http.MethodGet, "http://localhost", http.NoBody)
		req.Header.Add("X-Forwarded-For", "1.2.3.4, 2.3.4.5")
		assert.Equal(t, "1.2.3.4", ExtractRealIP(req))
	})

	t.Run("X-Real-IP header", func(t *testing.T) {
		req, _ := http.NewRequest(http.MethodGet, "http://localhost", http.NoBody)
		req.Header.Add("X-Real-IP", "1.2.3.4")
		assert.Equal(t, "1.2.3.4", ExtractRealIP(req))
	})

	t.Run("True-Client-IP header", func(t *testing.T) {
		req, _ := http.NewRequest(http.MethodGet, "http://localhost", http.NoBody)
		req.Header.Add("True-Client-IP", "1.2.3.4")
		assert.Equal(t, "1.2.3.4", ExtractRealIP(req))
	})

	t.Run("CF-Connecting-IP header", func(t *testing.T) {
		req, _ := http.NewRequest(http.MethodGet, "http://localhost", http.NoBody)
		req.Header.Add("CF-Connecting-IP", "1.2.3.4")
		assert.Equal(t, "1.2.3.4", ExtractRealIP(req))
	})

	t.Run("invalid value", func(t *testing.T) {
		req, _ := http.NewRequest(http.MethodGet, "http://localhost", http.NoBody)
		req.Header.Add("CF-Connecting-IP", "1.2.3.444")
		assert.Empty(t, ExtractRealIP(req))
	})

	t.Run("X-Forwarded-For header with whitespace", func(t *testing.T) {
		req, _ := http.NewRequest(http.MethodGet, "http://localhost", http.NoBody)
		req.Header.Add("X-Forwarded-For", "1.2.3.4 , 2.3.4.5")
		assert.Equal(t, "1.2.3.4", ExtractRealIP(req))
	})

	t.Run("invalid header falls through to the next one", func(t *testing.T) {
		req, _ := http.NewRequest(http.MethodGet, "http://localhost", http.NoBody)
		req.Header.Add("CF-Connecting-IP", "unknown")
		req.Header.Add("X-Real-IP", "203.0.113.5")
		assert.Equal(t, "203.0.113.5", ExtractRealIP(req))
	})
}

func TestIsUpgradeRequest(t *testing.T) {
	testCases := []struct {
		name     string
		headers  map[string][]string
		expected bool
	}{
		{
			name: "Valid WebSocket upgrade",
			headers: map[string][]string{
				"Connection": {"Upgrade"},
				"Upgrade":    {"websocket"},
			},
			expected: true,
		},
		{
			name: "Valid upgrade with multiple connection values",
			headers: map[string][]string{
				"Connection": {"keep-alive, Upgrade"},
				"Upgrade":    {"websocket"},
			},
			expected: true,
		},
		{
			name: "Valid upgrade with multiple protocol options",
			headers: map[string][]string{
				"Connection": {"Upgrade"},
				"Upgrade":    {"HTTP/2.0, SHTTP/1.3, IRC/6.9, websocket"},
			},
			expected: true,
		},
		{
			name: "Missing Connection header",
			headers: map[string][]string{
				"Upgrade": {"websocket"},
			},
			expected: false,
		},
		{
			name: "Connection header without Upgrade token",
			headers: map[string][]string{
				"Connection": {"keep-alive"},
				"Upgrade":    {"websocket"},
			},
			expected: false,
		},
		{
			name: "Missing Upgrade header",
			headers: map[string][]string{
				"Connection": {"Upgrade"},
			},
			expected: false,
		},
		{
			name: "Empty Upgrade header",
			headers: map[string][]string{
				"Connection": {"Upgrade"},
				"Upgrade":    {""},
			},
			expected: false,
		},
		{
			name: "Non-ASCII characters in Upgrade header",
			headers: map[string][]string{
				"Connection": {"Upgrade"},
				"Upgrade":    {"websocket-üニコ"},
			},
			expected: false,
		},
		{
			name: "Non-printable characters in Upgrade header",
			headers: map[string][]string{
				"Connection": {"Upgrade"},
				"Upgrade":    {"websocket\n"},
			},
			expected: false,
		},
		{
			name: "Case insensitive Connection header",
			headers: map[string][]string{
				"connection": {"Upgrade"},
				"Upgrade":    {"websocket"},
			},
			expected: true,
		},
		{
			name: "Case insensitive Upgrade token in Connection header",
			headers: map[string][]string{
				"Connection": {"upgrade"},
				"Upgrade":    {"websocket"},
			},
			expected: true,
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			header := http.Header{}
			for key, values := range tc.headers {
				for _, value := range values {
					header.Add(key, value)
				}
			}

			result := IsUpgradeRequest(&http.Request{Header: header})
			if result != tc.expected {
				t.Errorf("IsUpgradeRequest() = %v, want %v", result, tc.expected)
			}
		})
	}

	t.Run("tests the function with real-world header", func(t *testing.T) {
		wsHeader := http.Header{}
		wsHeader.Set("Connection", "Upgrade")
		wsHeader.Set("Upgrade", "websocket")
		wsHeader.Set("Sec-WebSocket-Key", "dGhlIHNhbXBsZSBub25jZQ==")
		wsHeader.Set("Sec-WebSocket-Version", "13")

		if !IsUpgradeRequest(&http.Request{Header: wsHeader}) {
			t.Error("Expected WebSocket headers to be recognized as upgrade request")
		}

		// HTTP/2 upgrade request
		http2Header := http.Header{}
		http2Header.Set("Connection", "Upgrade, HTTP2-Settings")
		http2Header.Set("Upgrade", "h2c")
		http2Header.Set("HTTP2-Settings", "AAMAAABkAAQAAP__")

		if !IsUpgradeRequest(&http.Request{Header: http2Header}) {
			t.Error("Expected HTTP/2 headers to be recognized as upgrade request")
		}

		// Regular HTTP request (not an upgrade)
		regularHeader := http.Header{}
		regularHeader.Set("Connection", "keep-alive")
		regularHeader.Set("Accept", "text/html,application/xhtml+xml")
		regularHeader.Set("User-Agent", "Mozilla/5.0")

		if IsUpgradeRequest(&http.Request{Header: regularHeader}) {
			t.Error("Expected regular HTTP headers to not be recognized as upgrade request")
		}
	})
}

func normalizeLineEndings(s string) string {
	return strings.ReplaceAll(s, "\r\n", "\n")
}

func testHTTPResponse(body io.ReadCloser) *http.Response {
	contentLength := int64(17)
	if body == nil || body == http.NoBody {
		contentLength = 0
	}

	return &http.Response{
		Status:        "200 OK",
		StatusCode:    http.StatusOK,
		Proto:         "HTTP/1.1",
		ProtoMajor:    1,
		ProtoMinor:    1,
		Header:        http.Header{"Key": []string{"value"}},
		Body:          body,
		ContentLength: contentLength,
	}
}

func testHTTPRequest(t *testing.T, body io.Reader) *http.Request {
	t.Helper()

	req, err := http.NewRequest(http.MethodPost, "http://localhost", body)
	require.NoError(t, err)
	req.Header.Set("Content-Type", "text/plain")
	if body != nil {
		req.Header.Set("Content-Length", "16")
	}

	return req
}

func TestExtractRealIPExplicitHeaders(t *testing.T) {
	req, _ := http.NewRequest(http.MethodGet, "http://localhost", http.NoBody)
	// a spoofed header outside the trusted list must be ignored even though
	// the default priority would prefer it
	req.Header.Set("CF-Connecting-IP", "6.6.6.6")
	req.Header.Set("X-Forwarded-For", "203.0.113.7, 10.0.0.1")

	assert.Equal(t, "203.0.113.7", ExtractRealIP(req, "X-Forwarded-For"))
	assert.Empty(t, ExtractRealIP(req, "X-Real-IP"), "absent trusted header yields no IP")
}
