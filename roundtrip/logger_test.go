package roundtrip

import (
	"encoding/json"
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

func TestLogger(t *testing.T) {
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
	resp, err := Wrap(rt, Logger(-1, log)).RoundTrip(req)
	require.NoError(t, err)

	defer resp.Body.Close()

	b, err := io.ReadAll(resp.Body)
	require.NoError(t, err)
	assert.Equal(t, "response body", string(b))
	assert.Equal(t, http.StatusOK, resp.StatusCode)
	require.Len(t, logs.All(), 2)

	{ // request
		entry := logs.All()[0]
		assert.Equal(t, "Sending HTTP request", entry.Message)
		act := entry.Attrs["request"].(map[string]any)
		exp := map[string]any{
			"remote_addr": "",
			"host":        "",
			"proto":       "HTTP/1.1",
			"method":      "GET",
			"url":         "/blah",
			"path":        "/blah",
			"query":       make(map[string]string),
			"header":      make(map[string]string),
			"body":        "request body",
		}
		assert.Equal(t, exp, act)
	}

	{ // response
		entry := logs.All()[1]
		assert.Equal(t, "Received HTTP response", entry.Message)
		act := logs.All()[1].Attrs["response"].(map[string]any)
		exp := map[string]any{
			"proto":       "",
			"header":      make(map[string]string),
			"body":        "response body",
			"status_code": int64(200),
		}
		assert.Equal(t, exp, act)

		act = nested(entry.Attrs, "request").(map[string]any)
		exp = map[string]any{
			"remote_addr": "",
			"host":        "",
			"proto":       "HTTP/1.1",
			"method":      "GET",
			"url":         "/blah",
			"path":        "/blah",
			"query":       make(map[string]string),
			"header":      make(map[string]string),
			"body":        "request body",
		}
		assert.Equal(t, exp, act)
	}

	{ // request
		entry := logs.All()[1]
		act := nested(entry.Attrs, "request").(map[string]any)
		exp := map[string]any{
			"remote_addr": "",
			"host":        "",
			"proto":       "HTTP/1.1",
			"method":      "GET",
			"url":         "/blah",
			"path":        "/blah",
			"query":       make(map[string]string),
			"header":      make(map[string]string),
			"body":        "request body",
		}
		assert.Equal(t, exp, act)
	}
}

func TestRequestLogger(t *testing.T) {
	t.Run("checks logs", func(t *testing.T) {
		rt := Func(func(r *http.Request) (*http.Response, error) {
			return nil, nil
		})

		log, logs := logtest.New()

		req, err := http.NewRequest(http.MethodGet, "/blah", strings.NewReader(`{"msg":"ok"}`))
		require.NoError(t, err)
		req.Header.Set("Content-Type", "application/json; charset=utf-8")
		req.Header.Set("My-Header", "my-value")
		resp, err := Wrap(rt, RequestLogger(-1, log)).RoundTrip(req)
		require.NoError(t, err)
		require.Nil(t, resp)

		require.Len(t, logs.All(), 1)

		entry := logs.All()[0]
		assert.Equal(t, "Sending HTTP request", entry.Message)
		act := entry.Attrs["request"].(map[string]any)
		exp := map[string]any{
			"remote_addr": "",
			"host":        "",
			"proto":       "HTTP/1.1",
			"method":      "GET",
			"url":         "/blah",
			"path":        "/blah",
			"query":       make(map[string]string),
			"header": map[string]string{
				"Content-Type": "application/json; charset=utf-8",
				"My-Header":    "my-value",
			},
			"body": map[string]any{"msg": "ok"},
		}
		expJSON, _ := json.Marshal(exp)
		actJSON, err := json.Marshal(act)
		require.NoError(t, err)
		assert.JSONEq(t, string(expJSON), string(actJSON))
	})

	t.Run("checks not logging if log level is higher than DEBUG, but request info in context", func(t *testing.T) {
		log, logs := logtest.NewAt(slog.LevelInfo)

		rt := Func(func(r *http.Request) (*http.Response, error) {
			attrs := slogx.ContextAttrs(r.Context())
			require.Len(t, attrs, 1)
			require.Equal(t, "request", attrs[0].Key)
			// materialize the stored request attr into a nested map via the recorder
			matLog, matRec := logtest.New()
			matLog.LogAttrs(r.Context(), slog.LevelInfo, "x", attrs[0])
			act := matRec.All()[0].Attrs["request"].(map[string]any)
			exp := map[string]any{
				"remote_addr": "",
				"host":        "",
				"proto":       "HTTP/1.1",
				"method":      "GET",
				"url":         "/blah",
				"path":        "/blah",
				"query":       make(map[string]string),
				"header": map[string]string{
					"My-Header": "my-value",
				},
				"body": "request body",
			}
			require.Equal(t, exp, act)

			return nil, nil
		})

		req, _ := http.NewRequest(http.MethodGet, "/blah", strings.NewReader("request body"))
		req.Header.Set("My-Header", "my-value")
		resp, err := Wrap(rt, RequestLogger(-1, log)).RoundTrip(req)
		require.NoError(t, err)
		require.Nil(t, resp)

		require.Empty(t, logs.All())
	})

	t.Run("checks float overflow in log message", func(t *testing.T) {
		rt := Func(func(r *http.Request) (*http.Response, error) {
			return nil, nil
		})

		log, logs := logtest.New()

		req, err := http.NewRequest(http.MethodGet, "/blah", strings.NewReader(`{"number":17238050501001102002}`))
		req.Header.Set("Content-Type", "application/json; charset=utf-8")
		require.NoError(t, err)
		resp, err := Wrap(rt, RequestLogger(-1, log)).RoundTrip(req)
		require.NoError(t, err)
		require.Nil(t, resp)

		require.Len(t, logs.All(), 1)

		entry := logs.All()[0]
		assert.Equal(t, "Sending HTTP request", entry.Message)

		// the JSON body is preserved verbatim as json.RawMessage, so a large
		// integer is not truncated to a float
		reqAttr := entry.Attrs["request"].(map[string]any)
		body := reqAttr["body"].(json.RawMessage)
		assert.JSONEq(t, `{"number":17238050501001102002}`, string(body))
	})
}

func TestResponseLogger(t *testing.T) {
	t.Run("checks logs", func(t *testing.T) {
		rt := Func(func(r *http.Request) (*http.Response, error) {
			return &http.Response{
				StatusCode: http.StatusOK,
				ProtoMajor: 1,
				ProtoMinor: 1,
				Header: http.Header{
					"Content-Type": []string{"application/json; charset=utf-8"},
					"My-Header":    []string{"my-value"},
				},
				Body: io.NopCloser(strings.NewReader(`{"msg":"ok"}`)),
			}, nil
		})

		log, logs := logtest.New()

		req, err := http.NewRequest(http.MethodGet, "/blah", http.NoBody)
		require.NoError(t, err)
		resp, err := Wrap(rt, ResponseLogger(-1, log)).RoundTrip(req)
		require.NoError(t, err)

		defer resp.Body.Close()

		b, err := io.ReadAll(resp.Body)
		require.NoError(t, err)
		assert.JSONEq(t, `{"msg":"ok"}`, string(b))
		assert.Equal(t, http.StatusOK, resp.StatusCode)
		require.Len(t, logs.All(), 1)

		entry := logs.All()[0]
		assert.Equal(t, "Received HTTP response", entry.Message)
		act := entry.Attrs["response"].(map[string]any)
		exp := map[string]any{
			"proto": "",
			"header": map[string]string{
				"Content-Type": "application/json; charset=utf-8",
				"My-Header":    "my-value",
			},
			"body":        map[string]any{"msg": "ok"},
			"status_code": int64(200),
		}
		expJSON, _ := json.Marshal(exp)
		actJSON, err := json.Marshal(act)
		require.NoError(t, err)
		assert.JSONEq(t, string(expJSON), string(actJSON))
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
		resp, err := Wrap(rt, ResponseLogger(-1, log)).RoundTrip(req)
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
		resp, err := Wrap(rt, ResponseLogger(-1, log)).RoundTrip(req)
		require.NoError(t, err)

		defer resp.Body.Close()

		b, err := io.ReadAll(resp.Body)
		require.NoError(t, err)
		assert.Equal(t, "response body", string(b))
		assert.Equal(t, http.StatusBadRequest, resp.StatusCode)
		require.Len(t, logs.All(), 1)

		entry := logs.All()[0]
		assert.Equal(t, slog.LevelWarn, entry.Level)
		assert.Equal(t, "Received HTTP response", entry.Message)
		act := entry.Attrs["response"].(map[string]any)
		exp := map[string]any{
			"proto":       "",
			"header":      make(map[string]string),
			"body":        "response body",
			"status_code": int64(400),
		}
		assert.Equal(t, exp, act)
	})

	t.Run("checks float overflow in log message", func(t *testing.T) {
		rt := Func(func(r *http.Request) (*http.Response, error) {
			return &http.Response{
				StatusCode: http.StatusOK,
				ProtoMajor: 1,
				ProtoMinor: 1,
				Header: http.Header{
					"Content-Type": []string{"application/json; charset=utf-8"},
					"My-Header":    []string{"my-value"},
				},
				Body: io.NopCloser(strings.NewReader(`{"number":17238050501001102002}`)),
			}, nil
		})

		log, logs := logtest.New()

		req, err := http.NewRequest(http.MethodGet, "/blah", http.NoBody)
		require.NoError(t, err)
		resp, err := Wrap(rt, ResponseLogger(-1, log)).RoundTrip(req)
		require.NoError(t, err)

		defer resp.Body.Close()

		b, err := io.ReadAll(resp.Body)
		require.NoError(t, err)
		assert.Equal(t, `{"number":17238050501001102002}`, string(b))
		assert.Equal(t, http.StatusOK, resp.StatusCode)
		require.Len(t, logs.All(), 1)

		entry := logs.All()[0]
		assert.Equal(t, "Received HTTP response", entry.Message)

		// the JSON body is preserved verbatim as json.RawMessage, so a large
		// integer is not truncated to a float
		respAttr := entry.Attrs["response"].(map[string]any)
		body := respAttr["body"].(json.RawMessage)
		assert.JSONEq(t, `{"number":17238050501001102002}`, string(body))
	})

	t.Run("logs error without response", func(t *testing.T) {
		giveErr := errors.New("connection refused")
		rt := Func(func(r *http.Request) (*http.Response, error) {
			return nil, giveErr
		})

		log, logs := logtest.New()

		req, err := http.NewRequest(http.MethodGet, "/blah", http.NoBody)
		require.NoError(t, err)

		resp, err := Wrap(rt, ResponseLogger(-1, log)).RoundTrip(req)
		require.ErrorIs(t, err, giveErr)
		assert.Nil(t, resp)

		require.Len(t, logs.All(), 1)

		entry := logs.All()[0]
		assert.Equal(t, slog.LevelWarn, entry.Level)
		assert.Equal(t, "Request failed", entry.Message)

		loggedErr, ok := entry.Attrs["error"].(error)
		require.True(t, ok)
		require.EqualError(t, loggedErr, giveErr.Error())
		assert.Contains(t, entry.Attrs, "duration")
		assert.NotContains(t, entry.Attrs, "response")
	})

	t.Run("logs error with response", func(t *testing.T) {
		giveErr := errors.New("unexpected EOF")
		rt := Func(func(r *http.Request) (*http.Response, error) {
			return &http.Response{
				StatusCode: http.StatusBadGateway,
				Header: http.Header{
					"Content-Type": []string{"text/plain"},
				},
				Body: io.NopCloser(strings.NewReader("partial body")),
			}, giveErr
		})

		log, logs := logtest.New()

		req, err := http.NewRequest(http.MethodGet, "/blah", http.NoBody)
		require.NoError(t, err)

		resp, err := Wrap(rt, ResponseLogger(-1, log)).RoundTrip(req)
		require.ErrorIs(t, err, giveErr)
		assert.NotNil(t, resp)

		defer resp.Body.Close()

		require.Len(t, logs.All(), 1)

		entry := logs.All()[0]
		assert.Equal(t, slog.LevelWarn, entry.Level)
		assert.Equal(t, "Request failed", entry.Message)

		loggedErr, ok := entry.Attrs["error"].(error)
		require.True(t, ok)
		require.EqualError(t, loggedErr, giveErr.Error())
		assert.Contains(t, entry.Attrs, "duration")
		assert.Contains(t, entry.Attrs, "response")

		act := entry.Attrs["response"].(map[string]any)
		assert.Equal(t, int64(http.StatusBadGateway), act["status_code"])
		assert.Equal(t, "partial body", act["body"])
	})
}

func TestResponseLoggerSkipsUpgradeResponseBody(t *testing.T) {
	log, rec := logtest.New()

	body := &trackedBody{r: strings.NewReader("hijacked stream")}
	next := Func(func(*http.Request) (*http.Response, error) {
		return &http.Response{
			StatusCode: http.StatusSwitchingProtocols,
			Body:       body,
			Header:     http.Header{"Upgrade": []string{"websocket"}, "Connection": []string{"Upgrade"}},
		}, nil
	})

	req, err := http.NewRequest(http.MethodGet, "http://example.com", http.NoBody)
	require.NoError(t, err)
	req.Header.Set("Connection", "Upgrade")
	req.Header.Set("Upgrade", "websocket")

	resp, err := ResponseLogger(-1, log)(next).RoundTrip(req)
	require.NoError(t, err)

	assert.Same(t, body, resp.Body, "the upgraded stream must not be consumed or replaced")
	assert.False(t, body.closed, "the upgraded stream must not be closed")
	require.Equal(t, 1, rec.Len())
	assert.Equal(t, "Received HTTP response", rec.All()[0].Message)
}

func TestResponseLoggerClosesBodyOnExtractError(t *testing.T) {
	// the response is abandoned when its info cannot be extracted; leaving the
	// body unclosed would leak the connection
	body := &closeTrackingBody{r: errReader{}}
	rt := Func(func(*http.Request) (*http.Response, error) {
		return &http.Response{StatusCode: http.StatusOK, Body: body}, nil
	})

	log, _ := logtest.New()

	req, err := http.NewRequest(http.MethodGet, "http://localhost", http.NoBody)
	require.NoError(t, err)

	resp, err := Wrap(rt, ResponseLogger(8, log)).RoundTrip(req)
	require.Error(t, err)
	assert.Nil(t, resp)
	assert.True(t, body.closed, "the abandoned response body must be closed")
}
