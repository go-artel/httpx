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

func TestResponseInfo(t *testing.T) {
	t.Run("no limit body dump", func(t *testing.T) {
		resp := &http.Response{
			Status:        "200 OK",
			StatusCode:    http.StatusOK,
			Proto:         "HTTP/1.1",
			ProtoMajor:    1,
			ProtoMinor:    1,
			Header:        http.Header{"Key": []string{"value"}},
			Body:          io.NopCloser(strings.NewReader("my super response")),
			ContentLength: 17,
		}
		act, err := ExtractResponseInfo(resp, -1)
		require.NoError(t, err)
		assert.Equal(t, 200, act.StatusCode)
		assert.Equal(t, "HTTP/1.1", act.Proto)
		assert.Equal(t, map[string]string{"Key": "value"}, act.Header)
		assert.Equal(t, "my super response", string(act.Body))
	})

	t.Run("limit body dump", func(t *testing.T) {
		resp := &http.Response{
			Body:          io.NopCloser(strings.NewReader("my super response")),
			ContentLength: 17,
		}
		act, err := ExtractResponseInfo(resp, 8)
		require.NoError(t, err)
		assert.Equal(t, "my super... truncated ...", string(act.Body))
	})

	t.Run("no body dump", func(t *testing.T) {
		resp := &http.Response{
			Body:          io.NopCloser(strings.NewReader("my super response")),
			ContentLength: 17,
		}
		act, err := ExtractResponseInfo(resp, 0)
		require.NoError(t, err)
		assert.Empty(t, act.Body)
	})

	t.Run("empty body", func(t *testing.T) {
		resp := &http.Response{
			Body: http.NoBody,
		}
		act, err := ExtractResponseInfo(resp, 8)
		require.NoError(t, err)
		assert.Empty(t, act.Body)
	})

	t.Run("unexpected maxBodySize", func(t *testing.T) {
		resp := &http.Response{
			Body:          io.NopCloser(strings.NewReader("my super response")),
			ContentLength: 17,
		}
		act, err := ExtractResponseInfo(resp, -99)
		require.NoError(t, err)
		assert.Empty(t, act.Body)
	})

	t.Run("nil body", func(t *testing.T) {
		resp := &http.Response{
			Body: nil,
		}
		act, err := ExtractResponseInfo(resp, 99)
		require.NoError(t, err)
		assert.Empty(t, act.Body)
	})

	t.Run("limit body but no reached", func(t *testing.T) {
		resp := &http.Response{
			Status:        "200 OK",
			StatusCode:    http.StatusOK,
			Proto:         "HTTP/1.1",
			ProtoMajor:    1,
			ProtoMinor:    1,
			Header:        http.Header{"Key": []string{"value"}},
			Body:          io.NopCloser(strings.NewReader("my super response")),
			ContentLength: 17,
		}
		act, err := ExtractResponseInfo(resp, 500)
		require.NoError(t, err)
		assert.Equal(t, 200, act.StatusCode)
		assert.Equal(t, "HTTP/1.1", act.Proto)
		assert.Equal(t, map[string]string{"Key": "value"}, act.Header)
		assert.Equal(t, "my super response", string(act.Body))
	})
}

func TestResponseInfoNegativeMaxBodySizeKeepsBody(t *testing.T) {
	resp := &http.Response{
		Body:          io.NopCloser(strings.NewReader("my super response")),
		ContentLength: 17,
	}

	act, err := ExtractResponseInfo(resp, -99)
	require.NoError(t, err)
	assert.Empty(t, act.Body)

	body, err := io.ReadAll(resp.Body)
	require.NoError(t, err)
	assert.Equal(t, "my super response", string(body), "out-of-range maxBodySize must not consume the body")
}

func TestResponseInfoRestoresBodyAfterTruncatedDump(t *testing.T) {
	resp := &http.Response{
		Body:          io.NopCloser(strings.NewReader("my super response")),
		ContentLength: 17,
	}

	act, err := ExtractResponseInfo(resp, 8)
	require.NoError(t, err)
	assert.Equal(t, "my super... truncated ...", string(act.Body))

	body, err := io.ReadAll(resp.Body)
	require.NoError(t, err)
	assert.Equal(t, "my super response", string(body))
}

func TestResponseInfoNonCanonicalHeaderKeys(t *testing.T) {
	resp := &http.Response{
		Header: http.Header{"x-trace-id": {"abc"}},
		Body:   http.NoBody,
	}

	act, err := ExtractResponseInfo(resp, 0)
	require.NoError(t, err)
	assert.Equal(t, map[string]string{"X-Trace-Id": "abc"}, act.Header)
}

func TestResponseInfo_MarshalJSON(t *testing.T) {
	respInfo := ResponseInfo{
		Proto:      "Proto",
		StatusCode: 200,
		Header:     map[string]string{"Key": "Value"},
		Body:       []byte("Body"),
	}

	act, err := json.Marshal(respInfo)
	require.NoError(t, err)

	exp := `{"proto":"Proto","status_code":200,"header":{"Key":"Value"},"body":"Body"}`
	assert.Equal(t, exp, string(act))
}

func TestResponseInfo_UnmarshalJSON(t *testing.T) {
	var act ResponseInfo
	j := `{"proto":"Proto","status_code":200,"header":{"Key":"Value"},"body":"Body"}`
	require.NoError(t, json.Unmarshal([]byte(j), &act))
	exp := ResponseInfo{
		Proto:      "Proto",
		StatusCode: 200,
		Header:     map[string]string{"Key": "Value"},
		Body:       []byte("Body"),
	}
	require.Equal(t, exp, act)
}
