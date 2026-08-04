package roundtrip

import (
	"errors"
	"io"
	"log/slog"
	"net/http"
	"strings"
	"testing"

	"github.com/go-artel/slogx"
	"github.com/go-artel/slogx/logtest"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestDumper(t *testing.T) {
	normalizeLineEndings := func(s string) string {
		return strings.ReplaceAll(s, "\r\n", "\n")
	}

	rt := Func(func(r *http.Request) (*http.Response, error) {
		return &http.Response{
			StatusCode: http.StatusOK,
			ProtoMajor: 1,
			ProtoMinor: 1,
			Body:       io.NopCloser(strings.NewReader("response body")),
		}, nil
	})

	base, logs := logtest.New()
	log := slog.New(slogx.NewHandler(base.Handler()))

	req, _ := http.NewRequest(http.MethodGet, "/blah", strings.NewReader("request body"))
	resp, err := Wrap(rt, Dumper(-1, log)).RoundTrip(req)
	require.NoError(t, err)

	defer resp.Body.Close()

	b, err := io.ReadAll(resp.Body)
	require.NoError(t, err)
	assert.Equal(t, "response body", string(b))
	assert.Equal(t, http.StatusOK, resp.StatusCode)

	require.Len(t, logs.All(), 2)
	expReq := `GET /blah HTTP/1.1

request body`
	expResp := `HTTP/1.1 200 OK
Connection: close

response body`

	{ // request
		entry := logs.All()[0]
		assert.Equal(t, "Sending HTTP request", entry.Message)
		assert.Equal(t, expReq, normalizeLineEndings(entry.Attrs["request_dump"].(string)))
	}

	{ // response
		entry := logs.All()[1]
		assert.Equal(t, "Received HTTP response", entry.Message)
		assert.Equal(t, expResp, normalizeLineEndings(entry.Attrs["response_dump"].(string)))
		assert.Equal(t, expReq, normalizeLineEndings(nested(entry.Attrs, "request_dump").(string)))
	}
}

func TestResponseDumper(t *testing.T) {
	normalizeLineEndings := func(s string) string {
		return strings.ReplaceAll(s, "\r\n", "\n")
	}

	t.Run("checks logs", func(t *testing.T) {
		rt := Func(func(r *http.Request) (*http.Response, error) {
			return &http.Response{
				StatusCode: http.StatusOK,
				ProtoMajor: 1,
				ProtoMinor: 1,
				Body:       io.NopCloser(strings.NewReader("response body")),
			}, nil
		})

		log, logs := logtest.New()

		req, _ := http.NewRequest(http.MethodGet, "/blah", http.NoBody)
		resp, err := Wrap(rt, ResponseDumper(-1, log)).RoundTrip(req)
		require.NoError(t, err)

		defer resp.Body.Close()

		b, err := io.ReadAll(resp.Body)
		require.NoError(t, err)
		assert.Equal(t, "response body", string(b))
		assert.Equal(t, http.StatusOK, resp.StatusCode)

		require.Len(t, logs.All(), 1)
		expResp := `HTTP/1.1 200 OK
Connection: close

response body`

		entry := logs.All()[0]
		assert.Equal(t, "Received HTTP response", entry.Message)
		assert.Equal(t, expResp, normalizeLineEndings(entry.Attrs["response_dump"].(string)))
	})

	t.Run("checks not logging if log level is higher than DEBUG", func(t *testing.T) {
		rt := Func(func(r *http.Request) (*http.Response, error) {
			return &http.Response{
				StatusCode: http.StatusOK,
				ProtoMajor: 1,
				ProtoMinor: 1,
				Body:       io.NopCloser(strings.NewReader("response body")),
			}, nil
		})

		log, logs := logtest.NewAt(slog.LevelInfo)

		req, _ := http.NewRequest(http.MethodGet, "/blah", http.NoBody)
		resp, err := Wrap(rt, ResponseDumper(-1, log)).RoundTrip(req)
		require.NoError(t, err)

		defer resp.Body.Close()

		b, err := io.ReadAll(resp.Body)
		require.NoError(t, err)
		assert.Equal(t, "response body", string(b))
		assert.Equal(t, http.StatusOK, resp.StatusCode)
		require.Empty(t, logs.All())
	})

	t.Run("checks WARN level if status code >= 4xx", func(t *testing.T) {
		rt := Func(func(r *http.Request) (*http.Response, error) {
			return &http.Response{
				StatusCode: http.StatusBadRequest,
				ProtoMajor: 1,
				ProtoMinor: 1,
				Body:       io.NopCloser(strings.NewReader("response body")),
			}, nil
		})

		log, logs := logtest.NewAt(slog.LevelInfo)

		req, _ := http.NewRequest(http.MethodGet, "/blah", http.NoBody)
		resp, err := Wrap(rt, ResponseDumper(-1, log)).RoundTrip(req)
		require.NoError(t, err)

		defer resp.Body.Close()

		b, err := io.ReadAll(resp.Body)
		require.NoError(t, err)
		assert.Equal(t, "response body", string(b))
		assert.Equal(t, http.StatusBadRequest, resp.StatusCode)

		require.Len(t, logs.All(), 1)
		expResp := `HTTP/1.1 400 Bad Request
Connection: close

response body`

		entry := logs.All()[0]
		assert.Equal(t, slog.LevelWarn, entry.Level)
		assert.Equal(t, "Received HTTP response", entry.Message)
		assert.Equal(t, expResp, normalizeLineEndings(entry.Attrs["response_dump"].(string)))
	})
}

func TestRequestDumper(t *testing.T) {
	normalizeLineEndings := func(s string) string {
		return strings.ReplaceAll(s, "\r\n", "\n")
	}

	t.Run("checks logs", func(t *testing.T) {
		rt := Func(func(r *http.Request) (*http.Response, error) {
			assert.Equal(t, "text/plain", r.Header.Get("Content-Type"))
			body, err := io.ReadAll(r.Body)
			require.NoError(t, err)
			assert.Equal(t, "my super request", string(body))

			return nil, nil
		})

		log, logs := logtest.New()

		req, _ := http.NewRequest(http.MethodPost, "/blah", strings.NewReader("my super request"))
		req.Header.Set("Content-Type", "text/plain")

		resp, err := Wrap(rt, RequestDumper(-1, log)).RoundTrip(req)
		require.NoError(t, err)
		assert.Nil(t, resp)

		require.Len(t, logs.All(), 1)
		expReq := `POST /blah HTTP/1.1
Content-Type: text/plain

my super request`

		entry := logs.All()[0]
		assert.Equal(t, "Sending HTTP request", entry.Message)
		assert.Equal(t, expReq, normalizeLineEndings(entry.Attrs["request_dump"].(string)))
	})

	t.Run("checks error dumping request", func(t *testing.T) {
		rt := Func(func(r *http.Request) (*http.Response, error) {
			return nil, nil
		})

		log, logs := logtest.New()

		req, _ := http.NewRequest(http.MethodPost, "/blah", errReader{})

		resp, err := Wrap(rt, RequestDumper(-1, log)).RoundTrip(req)
		require.Error(t, err)
		assert.Nil(t, resp)

		require.Len(t, logs.All(), 1)
		entry := logs.All()[0]
		assert.Equal(t, slog.LevelWarn, entry.Level)
		assert.Equal(t, "Failed to dump request", entry.Message)
		loggedErr, ok := entry.Attrs["error"].(error)
		require.True(t, ok)
		assert.Error(t, loggedErr)
	})
}

type errReader struct{}

func (errReader) Read([]byte) (int, error) {
	return 0, errors.New("read error")
}

func nested(obj map[string]any, path string) any {
	pp := strings.Split(path, ".")

	for i, p := range pp {
		if i == len(pp)-1 {
			return obj[p]
		}
		obj = obj[p].(map[string]any)
	}

	return obj
}

func TestResponseDumperSkipsUpgradeResponseBody(t *testing.T) {
	log, rec := logtest.New()

	body := &trackedBody{r: strings.NewReader("hijacked stream")}
	next := Func(func(*http.Request) (*http.Response, error) {
		return &http.Response{
			StatusCode: http.StatusSwitchingProtocols,
			ProtoMajor: 1,
			ProtoMinor: 1,
			Body:       body,
			Header:     http.Header{"Upgrade": []string{"websocket"}, "Connection": []string{"Upgrade"}},
		}, nil
	})

	req, err := http.NewRequest(http.MethodGet, "http://example.com", http.NoBody)
	require.NoError(t, err)
	req.Header.Set("Connection", "Upgrade")
	req.Header.Set("Upgrade", "websocket")

	resp, err := ResponseDumper(-1, log)(next).RoundTrip(req)
	require.NoError(t, err)

	assert.Same(t, body, resp.Body, "the upgraded stream must not be consumed or replaced")
	assert.False(t, body.closed, "the upgraded stream must not be closed")
	require.Equal(t, 1, rec.Len())

	entry := rec.All()[0]
	assert.Equal(t, "Received HTTP response", entry.Message)
	assert.NotContains(t, entry.Attrs["response_dump"], "hijacked stream")
}

func TestResponseDumperClosesBodyOnDumpError(t *testing.T) {
	// the response is abandoned when it cannot be dumped; leaving the body
	// unclosed would leak the connection
	body := &closeTrackingBody{r: errReader{}}
	rt := Func(func(*http.Request) (*http.Response, error) {
		return &http.Response{
			StatusCode: http.StatusOK,
			Proto:      "HTTP/1.1",
			ProtoMajor: 1,
			ProtoMinor: 1,
			Body:       body,
		}, nil
	})

	log, _ := logtest.New()

	req, err := http.NewRequest(http.MethodGet, "http://localhost", http.NoBody)
	require.NoError(t, err)

	resp, err := Wrap(rt, ResponseDumper(8, log)).RoundTrip(req)
	require.Error(t, err)
	assert.Nil(t, resp)
	assert.True(t, body.closed, "the abandoned response body must be closed")
}
