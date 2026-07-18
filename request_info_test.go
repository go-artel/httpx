package httpx

import (
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestRequestInfo(t *testing.T) {
	t.Run("no limit body dump", func(t *testing.T) {
		req, _ := http.NewRequest(http.MethodPost, "http://localhost/asd?qwe=1", strings.NewReader(`my super request`))
		req.Header.Set("Content-Type", "text/plain")
		req.Header.Set("Content-Length", "16")
		req.RemoteAddr = "1.2.3.4"
		act, err := ExtractRequestInfo(req, -1)
		require.NoError(t, err)
		assert.Equal(t, "1.2.3.4", act.RemoteAddr)
		assert.Equal(t, "localhost", act.Host)
		assert.Equal(t, "HTTP/1.1", act.Proto)
		assert.Equal(t, "POST", act.Method)
		assert.Equal(t, "http://localhost/asd?qwe=1", act.URL)
		assert.Equal(t, "/asd", act.Path)
		assert.Equal(t, map[string]string{"qwe": "1"}, act.Query)
		assert.Equal(t, map[string]string{"Content-Length": "16", "Content-Type": "text/plain"}, act.Header)
		assert.Equal(t, "my super request", string(act.Body))
	})

	t.Run("limit body dump", func(t *testing.T) {
		req, _ := http.NewRequest(http.MethodPost, "http://localhost", strings.NewReader(`my super request`))
		req.Header.Set("Content-Type", "text/plain")
		req.Header.Set("Content-Length", "16")
		act, err := ExtractRequestInfo(req, 8)
		require.NoError(t, err)
		assert.Equal(t, "my super... truncated ...", string(act.Body))
	})

	t.Run("no body dump", func(t *testing.T) {
		req, _ := http.NewRequest(http.MethodPost, "http://localhost", strings.NewReader(`my super request`))
		req.Header.Set("Content-Type", "text/plain")
		req.Header.Set("Content-Length", "16")
		act, err := ExtractRequestInfo(req, 0)
		require.NoError(t, err)
		assert.Empty(t, act.Body)
	})

	t.Run("empty body", func(t *testing.T) {
		req, _ := http.NewRequest(http.MethodPost, "http://localhost", http.NoBody)
		req.Header.Set("Content-Type", "text/plain")
		req.Header.Set("Content-Length", "16")
		act, err := ExtractRequestInfo(req, 8)
		require.NoError(t, err)
		assert.Empty(t, act.Body)
	})

	t.Run("unexpected maxBodySize", func(t *testing.T) {
		req, _ := http.NewRequest(http.MethodPost, "http://localhost", strings.NewReader(`my super request`))
		req.Header.Set("Content-Type", "text/plain")
		req.Header.Set("Content-Length", "16")
		act, err := ExtractRequestInfo(req, -99)
		require.NoError(t, err)
		assert.Empty(t, act.Body)
	})

	t.Run("nil body", func(t *testing.T) {
		req, _ := http.NewRequest(http.MethodPost, "http://localhost", nil) //nolint:gocritic // have to check nil body
		req.Header.Set("Content-Type", "text/plain")
		act, err := ExtractRequestInfo(req, 99)
		require.NoError(t, err)
		assert.Empty(t, act.Body)
	})

	t.Run("get body via GetBody func", func(t *testing.T) {
		req, _ := http.NewRequest(http.MethodPost, "http://localhost", strings.NewReader(`request body`))
		req.GetBody = func() (io.ReadCloser, error) {
			return io.NopCloser(strings.NewReader(`request body from GetBody`)), nil
		}

		req.Header.Set("Content-Type", "text/plain")
		req.Header.Set("Content-Length", "16")

		act, err := ExtractRequestInfo(req, -1)
		require.NoError(t, err)
		assert.Equal(t, "request body from GetBody", string(act.Body))
	})

	t.Run("limit body but no reached", func(t *testing.T) {
		req, _ := http.NewRequest(http.MethodPost, "http://localhost/asd?qwe=1", strings.NewReader(`my super request`))
		req.Header.Set("Content-Type", "text/plain")
		req.Header.Set("Content-Length", "16")
		req.RemoteAddr = "1.2.3.4"
		act, err := ExtractRequestInfo(req, 500)
		require.NoError(t, err)
		assert.Equal(t, "1.2.3.4", act.RemoteAddr)
		assert.Equal(t, "localhost", act.Host)
		assert.Equal(t, "HTTP/1.1", act.Proto)
		assert.Equal(t, "POST", act.Method)
		assert.Equal(t, "http://localhost/asd?qwe=1", act.URL)
		assert.Equal(t, "/asd", act.Path)
		assert.Equal(t, map[string]string{"qwe": "1"}, act.Query)
		assert.Equal(t, map[string]string{"Content-Length": "16", "Content-Type": "text/plain"}, act.Header)
		assert.Equal(t, "my super request", string(act.Body))
	})
}

func TestRequestInfoNegativeMaxBodySizeKeepsBody(t *testing.T) {
	req, err := http.NewRequest(http.MethodPost, "http://localhost", strings.NewReader(`my super request`))
	require.NoError(t, err)

	act, err := ExtractRequestInfo(req, -99)
	require.NoError(t, err)
	assert.Empty(t, act.Body)

	body, err := io.ReadAll(req.Body)
	require.NoError(t, err)
	assert.Equal(t, "my super request", string(body), "out-of-range maxBodySize must not consume the body")
}

func TestRequestInfoGetBodyLeavesRequestBody(t *testing.T) {
	req, err := http.NewRequest(http.MethodPost, "http://localhost", strings.NewReader(`original body`))
	require.NoError(t, err)

	bodyCopy := &countingReadCloser{r: strings.NewReader(`request body from GetBody`)}
	req.GetBody = func() (io.ReadCloser, error) {
		return bodyCopy, nil
	}

	act, err := ExtractRequestInfo(req, -1)
	require.NoError(t, err)
	assert.Equal(t, "request body from GetBody", string(act.Body))
	assert.True(t, bodyCopy.closed, "the GetBody copy must be closed")

	body, err := io.ReadAll(req.Body)
	require.NoError(t, err)
	assert.Equal(t, "original body", string(body), "req.Body must stay untouched when GetBody is available")
}

func TestRequestInfoRestoresBodyAfterTruncatedDump(t *testing.T) {
	req, err := http.NewRequest(http.MethodPost, "http://localhost", strings.NewReader(`my super request`))
	require.NoError(t, err)

	act, err := ExtractRequestInfo(req, 8)
	require.NoError(t, err)
	assert.Equal(t, "my super... truncated ...", string(act.Body))

	body, err := io.ReadAll(req.Body)
	require.NoError(t, err)
	assert.Equal(t, "my super request", string(body))
}

func TestRequestInfoKeepsEncodedURL(t *testing.T) {
	req, err := http.NewRequest(http.MethodGet, "http://localhost/foo+bar/a%20b?q=a%26b&plus=1%2B2", http.NoBody)
	require.NoError(t, err)

	act, err := ExtractRequestInfo(req, 0)
	require.NoError(t, err)

	assert.Equal(t, "http://localhost/foo+bar/a%20b?q=a%26b&plus=1%2B2", act.URL)
	assert.Equal(t, "/foo+bar/a b", act.Path)
	assert.Equal(t, map[string]string{"q": "a&b", "plus": "1+2"}, act.Query)
}

func TestRequestInfoNonCanonicalHeaderKeys(t *testing.T) {
	req, err := http.NewRequest(http.MethodGet, "http://localhost", http.NoBody)
	require.NoError(t, err)
	req.Header = http.Header{"x-request-id": {"abc"}}

	act, err := ExtractRequestInfo(req, 0)
	require.NoError(t, err)
	assert.Equal(t, map[string]string{"X-Request-Id": "abc"}, act.Header)
}

func TestRequestInfo_MarshalJSON(t *testing.T) {
	reqInfo := RequestInfo{
		RemoteAddr: "RemoteAddr",
		Host:       "Host",
		Proto:      "Proto",
		Method:     "Method",
		URL:        "URL",
		Path:       "Path",
		Query:      map[string]string{"Key": "Value"},
		Header:     map[string]string{"Key": "Value"},
		Body:       []byte("Body"),
	}

	act, err := json.Marshal(reqInfo)
	require.NoError(t, err)

	exp := `{"remote_addr":"RemoteAddr","host":"Host","proto":"Proto","method":"Method","url":"URL","path":"Path","query":{"Key":"Value"},"header":{"Key":"Value"},"body":"Body"}`
	assert.Equal(t, exp, string(act))
}

func TestRequestInfo_UnmarshalJSON(t *testing.T) {
	var act RequestInfo
	j := `{"remote_addr":"RemoteAddr","host":"Host","proto":"Proto","method":"Method","url":"URL","path":"Path","query":{"Key":"Value"},"header":{"Key":"Value"},"body":"Body"}`
	require.NoError(t, json.Unmarshal([]byte(j), &act))
	exp := RequestInfo{
		RemoteAddr: "RemoteAddr",
		Host:       "Host",
		Proto:      "Proto",
		Method:     "Method",
		URL:        "URL",
		Path:       "Path",
		Query:      map[string]string{"Key": "Value"},
		Header:     map[string]string{"Key": "Value"},
		Body:       []byte("Body"),
	}
	require.Equal(t, exp, act)
}
