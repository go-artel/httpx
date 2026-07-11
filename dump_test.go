package httpx

import (
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestRequestDumper(t *testing.T) {
	headerWithLength := `POST / HTTP/1.1
Host: localhost
Content-Length: 16
Content-Type: text/plain

`

	tests := []struct {
		name        string
		body        io.Reader
		maxBodySize int
		expected    string
	}{
		{"no limit body dump", strings.NewReader(`my super request`), -1, headerWithLength + "my super request"},
		{"limit body dump", strings.NewReader(`my super request`), 8, headerWithLength + "my super... truncated ..."},
		{"no body dump", strings.NewReader(`my super request`), 0, headerWithLength},
		{"empty body", http.NoBody, 8, headerWithLength},
		{"unexpected maxBodySize", strings.NewReader(`my super request`), -99, headerWithLength},
		{
			name:        "nil body",
			body:        nil,
			maxBodySize: 99,
			expected: `POST / HTTP/1.1
Host: localhost
Content-Type: text/plain

`,
		},
		{"limit body but no reached", strings.NewReader(`my super request`), 500, headerWithLength + "my super request"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			act, err := DumpRequest(testHTTPRequest(t, tt.body), tt.maxBodySize)
			require.NoError(t, err)
			assert.Equal(t, tt.expected, normalizeLineEndings(string(act)))
		})
	}
}

func TestResponseDumper(t *testing.T) {
	headerWithLength := `HTTP/1.1 200 OK
Content-Length: 17
Key: value

`

	tests := []struct {
		name        string
		body        io.ReadCloser
		maxBodySize int
		expected    string
	}{
		{
			name:        "no limit body dump",
			body:        io.NopCloser(strings.NewReader("my super response")),
			maxBodySize: -1,
			expected:    headerWithLength + "my super response",
		},
		{
			name:        "limit body dump",
			body:        io.NopCloser(strings.NewReader("my super response")),
			maxBodySize: 8,
			expected:    headerWithLength + "my super... truncated ...",
		},
		{
			name:        "no body dump",
			body:        io.NopCloser(strings.NewReader("my super response")),
			maxBodySize: 0,
			expected:    headerWithLength,
		},
		{
			name:        "empty body",
			body:        http.NoBody,
			maxBodySize: -1,
			expected: `HTTP/1.1 200 OK
Key: value
Content-Length: 0

`,
		},
		{
			name:        "unexpected maxBodySize",
			body:        io.NopCloser(strings.NewReader("my super response")),
			maxBodySize: -99,
			expected:    headerWithLength,
		},
		{
			name:        "nil body",
			body:        nil,
			maxBodySize: 99,
			expected: `HTTP/1.1 200 OK
Key: value
Content-Length: 0

`,
		},
		{
			name:        "limit body but no reached",
			body:        io.NopCloser(strings.NewReader("my super response")),
			maxBodySize: 500,
			expected:    headerWithLength + "my super response",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			act, err := DumpResponse(testHTTPResponse(tt.body), tt.maxBodySize)
			require.NoError(t, err)
			assert.Equal(t, tt.expected, normalizeLineEndings(string(act)))
		})
	}
}
