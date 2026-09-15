package httpx

import (
	"errors"
	"io"
	"math"
	"net/http"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/go-artel/httpx/internal/bodybuf"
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

func TestDumpRequestBoundedRead(t *testing.T) {
	content := strings.Repeat("x", 1<<20)
	body := &countingReadCloser{r: strings.NewReader(content)}

	req, err := http.NewRequest(http.MethodPost, "http://localhost", nil) //nolint:gocritic // body is set below
	require.NoError(t, err)
	req.Body = body

	dump, err := DumpRequest(req, 8)
	require.NoError(t, err)

	assert.True(t, strings.HasSuffix(string(dump), "xxxxxxxx... truncated ..."))
	assert.LessOrEqual(t, body.read, 9, "dump must not read more than maxBodySize+1 bytes")

	restored, err := io.ReadAll(req.Body)
	require.NoError(t, err)
	assert.Equal(t, content, string(restored), "restored body must yield the entire original content")

	require.NoError(t, req.Body.Close())
	assert.True(t, body.closed, "closing the restored body must close the original one")
}

func TestDumpResponseBoundedRead(t *testing.T) {
	content := strings.Repeat("x", 1<<20)
	body := &countingReadCloser{r: strings.NewReader(content)}
	resp := testHTTPResponse(body)

	dump, err := DumpResponse(resp, 8)
	require.NoError(t, err)

	assert.True(t, strings.HasSuffix(string(dump), "xxxxxxxx... truncated ..."))
	assert.LessOrEqual(t, body.read, 9, "dump must not read more than maxBodySize+1 bytes")

	restored, err := io.ReadAll(resp.Body)
	require.NoError(t, err)
	assert.Equal(t, content, string(restored), "restored body must yield the entire original content")

	require.NoError(t, resp.Body.Close())
	assert.True(t, body.closed, "closing the restored body must close the original one")
}

func TestDumpRequestPreservesNoBody(t *testing.T) {
	req := testHTTPRequest(t, http.NoBody)

	_, err := DumpRequest(req, 8)
	require.NoError(t, err)

	assert.Equal(t, http.NoBody, req.Body, "http.NoBody must be preserved so client requests stay non-chunked")
}

func TestDumpRequestRestoresBody(t *testing.T) {
	tests := []struct {
		name        string
		maxBodySize int
	}{
		{"limit smaller than body", 8},
		{"limit equal to body", 16},
		{"limit larger than body", 500},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			req := testHTTPRequest(t, strings.NewReader(`my super request`))

			_, err := DumpRequest(req, tt.maxBodySize)
			require.NoError(t, err)

			body, err := io.ReadAll(req.Body)
			require.NoError(t, err)
			assert.Equal(t, "my super request", string(body))
		})
	}
}

func TestDumpRequestMaxIntLimit(t *testing.T) {
	req := testHTTPRequest(t, strings.NewReader("hello world"))

	_, err := DumpRequest(req, math.MaxInt)
	require.NoError(t, err)

	body, err := io.ReadAll(req.Body)
	require.NoError(t, err)
	assert.Equal(t, "hello world", string(body), "an overflowing limit must not destroy the body")
}

func TestDumpRequestClosesBodyOnReadError(t *testing.T) {
	for _, maxBodySize := range []int{8, -1} {
		body := &countingReadCloser{r: failingReader{}}

		req, err := http.NewRequest(http.MethodPost, "http://localhost", nil) //nolint:gocritic // body is set below
		require.NoError(t, err)
		req.Body = body

		_, err = DumpRequest(req, maxBodySize)
		require.Error(t, err)
		assert.True(t, body.closed, "the original body must be closed when reading it fails (maxBodySize=%d)", maxBodySize)
	}
}

// failingReader always fails to read.
type failingReader struct{}

func (failingReader) Read([]byte) (int, error) {
	return 0, errors.New("read error")
}

// countingReadCloser tracks how many bytes were read from it and whether it was closed.
type countingReadCloser struct {
	r      io.Reader
	read   int
	closed bool
}

func (c *countingReadCloser) Read(p []byte) (int, error) {
	n, err := c.r.Read(p)
	c.read += n

	return n, err
}

func (c *countingReadCloser) Close() error {
	c.closed = true

	return nil
}

func TestDumpBodyBufferedInPlace(t *testing.T) {
	t.Parallel()

	payload := []byte("buffered once, dumped twice")

	tests := []struct {
		name        string
		maxBodySize int
		want        string
	}{
		{name: "fits", maxBodySize: 100, want: "buffered once, dumped twice"},
		{name: "full", maxBodySize: -1, want: "buffered once, dumped twice"},
		{name: "truncated", maxBodySize: 8, want: "buffered... truncated ..."},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			body := bodybuf.New(payload)

			restored, dump, err := dumpBody(body, int64(len(payload)), tt.maxBodySize)
			require.NoError(t, err)
			assert.Equal(t, tt.want, string(dump))
			assert.Same(t, body, restored, "a buffered body is dumped in place")
			assert.Equal(t, string(payload), string(body.Bytes()), "the dump must not consume the body")

			// the dump is a copy: the body keeps yielding the original data
			// whatever the caller does with the dump text
			dump[0] = 'X'

			got, err := io.ReadAll(restored)
			require.NoError(t, err)
			assert.Equal(t, string(payload), string(got))
		})
	}
}

func TestDumpBodyBufferedPartiallyRead(t *testing.T) {
	t.Parallel()

	body := bodybuf.New([]byte("head|tail"))
	_, err := body.Read(make([]byte, 5))
	require.NoError(t, err)

	restored, dump, err := dumpBody(body, 9, -1)
	require.NoError(t, err)
	assert.Equal(t, "tail", string(dump), "only what the body still yields is dumped")

	got, err := io.ReadAll(restored)
	require.NoError(t, err)
	assert.Equal(t, "tail", string(got))
}

func TestDumpBodyRestoresBufferedBody(t *testing.T) {
	t.Parallel()

	restored, dump, err := dumpBody(io.NopCloser(strings.NewReader("payload")), 7, 100)
	require.NoError(t, err)
	assert.Equal(t, "payload", string(dump))
	assert.IsType(t, &bodybuf.Body{}, restored, "downstream dumps must find a buffered body")
}
