package middleware

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/go-artel/slogx"
	"github.com/go-artel/slogx/logtest"
	"github.com/gorilla/websocket"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestLogger(t *testing.T) {
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		assert.Equal(t, "application/json", r.Header.Get("Content-Type"))
		body, err := io.ReadAll(r.Body)
		assert.NoError(t, err)
		assert.JSONEq(t, `{"msg":"ok"}`, string(body))

		w.Header().Set("key", "value")
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		w.Write([]byte(`{"msg":"ok"}`))
	})

	base, rec := logtest.New()
	log := slog.New(slogx.NewHandler(base.Handler()))

	ts := httptest.NewServer(Wrap(handler, Logger(-1, log)))
	defer ts.Close()

	resp, err := http.Post(ts.URL, "application/json", strings.NewReader(`{"msg":"ok"}`))
	require.NoError(t, err)
	assert.Equal(t, http.StatusOK, resp.StatusCode)
	require.NoError(t, resp.Body.Close())
	require.Equal(t, 2, rec.Len())

	{ // request
		entry := rec.All()[0]
		assert.Equal(t, "Received request", entry.Message)
		act := entry.Attrs["request"].(map[string]any)
		exp := map[string]any{
			"remote_addr": act["remote_addr"], // can't predict this
			"host":        strings.TrimPrefix(ts.URL, "http://"),
			"proto":       "HTTP/1.1",
			"method":      "POST",
			"url":         "/",
			"path":        "/",
			"query":       make(map[string]string),
			"header": map[string]string{
				"Accept-Encoding": "gzip",
				"Content-Length":  "12",
				"Content-Type":    "application/json",
				"User-Agent":      "Go-http-client/1.1",
			},
			"body": map[string]any{"msg": "ok"},
		}
		expJSON, _ := json.Marshal(exp)
		actJSON, err := json.Marshal(act)
		require.NoError(t, err)
		assert.JSONEq(t, string(expJSON), string(actJSON))
	}

	{ // response
		entry := rec.All()[1]
		assert.Equal(t, "Generated response", entry.Message)
		act := entry.Attrs["response"].(map[string]any)
		exp := map[string]any{
			"proto": "HTTP/1.1",
			"header": map[string]string{
				"Key":            "value",
				"Content-Type":   "application/json",
				"Content-Length": "12",
			},
			"body": map[string]any{
				"msg": "ok",
			},
			"status_code": int64(200),
		}
		expJSON, _ := json.Marshal(exp)
		actJSON, err := json.Marshal(act)
		require.NoError(t, err)
		assert.JSONEq(t, string(expJSON), string(actJSON))
	}

	{ // request
		act := nested(rec.All()[1].Attrs, "request").(map[string]any)
		exp := map[string]any{
			"remote_addr": act["remote_addr"], // can't predict this
			"host":        strings.TrimPrefix(ts.URL, "http://"),
			"proto":       "HTTP/1.1",
			"method":      "POST",
			"url":         "/",
			"path":        "/",
			"query":       make(map[string]string),
			"header": map[string]string{
				"Accept-Encoding": "gzip",
				"Content-Length":  "12",
				"Content-Type":    "application/json",
				"User-Agent":      "Go-http-client/1.1",
			},
			"body": map[string]any{"msg": "ok"},
		}
		expJSON, _ := json.Marshal(exp)
		actJSON, err := json.Marshal(act)
		require.NoError(t, err)
		assert.JSONEq(t, string(expJSON), string(actJSON))
	}
}

func TestResponseLogger(t *testing.T) {
	t.Run("checks logs", func(t *testing.T) {
		handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("key", "value")
			w.Header().Set("Content-Type", "application/json; charset=utf-8")
			w.WriteHeader(http.StatusOK)
			w.Write([]byte(`{"msg":"ok"}`))
		})

		log, rec := logtest.New()

		ts := httptest.NewServer(Wrap(handler, ResponseLogger(-1, log)))
		defer ts.Close()

		resp, err := http.Get(ts.URL)
		require.NoError(t, err)
		assert.Equal(t, http.StatusOK, resp.StatusCode)
		body, err := io.ReadAll(resp.Body)
		require.NoError(t, err)
		require.NoError(t, resp.Body.Close())

		assert.JSONEq(t, `{"msg":"ok"}`, string(body))
		assert.Equal(t, "value", resp.Header.Get("key"))
		assert.Equal(t, "application/json; charset=utf-8", resp.Header.Get("Content-Type"))

		require.Equal(t, 1, rec.Len())
		act := nested(rec.All()[0].Attrs, "response").(map[string]any)
		exp := map[string]any{
			"proto": "HTTP/1.1",
			"header": map[string]string{
				"Key":            "value",
				"Content-Type":   "application/json; charset=utf-8",
				"Content-Length": "12",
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
		handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusOK)
			w.Write([]byte(`{"msg":"ok"}`))
		})

		log, rec := logtest.NewAt(slog.LevelInfo)

		ts := httptest.NewServer(Wrap(handler, ResponseLogger(-1, log)))
		defer ts.Close()

		resp, err := http.Get(ts.URL)
		require.NoError(t, err)
		assert.Equal(t, http.StatusOK, resp.StatusCode)
		body, err := io.ReadAll(resp.Body)
		require.NoError(t, err)
		require.NoError(t, resp.Body.Close())
		assert.JSONEq(t, `{"msg":"ok"}`, string(body))

		require.Equal(t, 0, rec.Len())
	})

	t.Run("checks WARN level if status code >= 4xx", func(t *testing.T) {
		handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("key", "value")
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusBadRequest)
			w.Write([]byte(`{"msg":"ok"}`))
		})

		log, rec := logtest.NewAt(slog.LevelInfo)

		ts := httptest.NewServer(Wrap(handler, ResponseLogger(8, log)))
		defer ts.Close()

		resp, err := http.Get(ts.URL)
		require.NoError(t, err)
		assert.Equal(t, http.StatusBadRequest, resp.StatusCode)
		body, err := io.ReadAll(resp.Body)
		require.NoError(t, err)
		require.NoError(t, resp.Body.Close())

		assert.JSONEq(t, `{"msg":"ok"}`, string(body))
		assert.Equal(t, "value", resp.Header.Get("key"))
		assert.Equal(t, "application/json", resp.Header.Get("Content-Type"))

		require.Equal(t, 1, rec.Len())
		assert.Equal(t, slog.LevelWarn, rec.All()[0].Level)
		act := nested(rec.All()[0].Attrs, "response").(map[string]any)
		exp := map[string]any{
			"proto": "HTTP/1.1",
			"header": map[string]string{
				"Key":            "value",
				"Content-Type":   "application/json",
				"Content-Length": "12",
			},
			"body":        `{"msg":"... truncated ...`,
			"status_code": int64(400),
		}
		assert.Equal(t, exp, act)
	})

	t.Run("checks ERROR level if status code >= 500", func(t *testing.T) {
		handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("key", "value")
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusInternalServerError)
			w.Write([]byte(`{"msg":"ok"}`))
		})

		log, rec := logtest.NewAt(slog.LevelInfo)

		ts := httptest.NewServer(Wrap(handler, ResponseLogger(8, log)))
		defer ts.Close()

		resp, err := http.Get(ts.URL)
		require.NoError(t, err)
		assert.Equal(t, http.StatusInternalServerError, resp.StatusCode)
		body, err := io.ReadAll(resp.Body)
		require.NoError(t, err)
		require.NoError(t, resp.Body.Close())

		assert.JSONEq(t, `{"msg":"ok"}`, string(body))
		assert.Equal(t, "value", resp.Header.Get("key"))
		assert.Equal(t, "application/json", resp.Header.Get("Content-Type"))

		require.Equal(t, 1, rec.Len())
		assert.Equal(t, slog.LevelError, rec.All()[0].Level)
		act := nested(rec.All()[0].Attrs, "response").(map[string]any)
		exp := map[string]any{
			"proto": "HTTP/1.1",
			"header": map[string]string{
				"Key":            "value",
				"Content-Type":   "application/json",
				"Content-Length": "12",
			},
			"body":        `{"msg":"... truncated ...`,
			"status_code": int64(500),
		}
		assert.Equal(t, exp, act)
	})

	t.Run("checks websocket connection", func(t *testing.T) {
		ctx, cancel := context.WithTimeout(t.Context(), 1*time.Second)
		defer cancel()

		handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			c, wsErr := (&websocket.Upgrader{}).Upgrade(w, r, nil)
			assert.NoError(t, wsErr)
			defer c.Close()

			for range 5 {
				mt, message, readErr := c.ReadMessage()
				assert.NoError(t, readErr)
				assert.NoError(t, c.WriteMessage(mt, message))
			}
		})

		log, rec := logtest.New()

		ts := httptest.NewServer(ResponseLogger(-1, log)(handler))
		defer ts.Close()

		{ // simulate websocket communication
			tsURL, err := url.Parse(ts.URL)
			require.NoError(t, err)
			tsURL.Scheme = "ws"
			ws, _, err := websocket.DefaultDialer.DialContext(ctx, tsURL.String(), nil)
			require.NoError(t, err)

			// Send message to server, read response and check to see if it's what we expect.
			for range 5 {
				require.NoError(t, ws.WriteMessage(websocket.TextMessage, []byte("hello")))
				_, p, err := ws.ReadMessage()
				require.NoError(t, err)
				require.Equal(t, "hello", string(p))
			}
			require.NoError(t, ws.Close())
		}

		require.Equal(t, 1, rec.Len())
		assert.Equal(t, slog.LevelDebug, rec.All()[0].Level)
		act := nested(rec.All()[0].Attrs, "response").(map[string]any)
		exp := map[string]any{
			"proto":       "HTTP/1.1",
			"header":      make(map[string]string),
			"body":        "",
			"status_code": int64(200),
		}
		assert.Equal(t, exp, act)
	})

	t.Run("checks float overflow in log message", func(t *testing.T) {
		handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("key", "value")
			w.Header().Set("Content-Type", "application/json; charset=utf-8")
			w.WriteHeader(http.StatusOK)
			w.Write([]byte(`{"number":17238050501001102002}`))
		})

		log, rec := logtest.New()

		ts := httptest.NewServer(Wrap(handler, ResponseLogger(-1, log)))
		defer ts.Close()

		resp, err := http.Get(ts.URL)
		require.NoError(t, err)
		assert.Equal(t, http.StatusOK, resp.StatusCode)
		body, err := io.ReadAll(resp.Body)
		require.NoError(t, err)
		require.NoError(t, resp.Body.Close())

		assert.Equal(t, `{"number":17238050501001102002}`, string(body))
		assert.Equal(t, "value", resp.Header.Get("key"))
		assert.Equal(t, "application/json; charset=utf-8", resp.Header.Get("Content-Type"))

		require.Equal(t, 1, rec.Len())
		entry := rec.All()[0]
		assert.Equal(t, "Generated response", entry.Message)

		// the JSON body is preserved verbatim as json.RawMessage, so a large
		// integer is not truncated to a float
		respAttr := entry.Attrs["response"].(map[string]any)
		respBody := respAttr["body"].(json.RawMessage)
		assert.JSONEq(t, `{"number":17238050501001102002}`, string(respBody))
	})
}

func TestRequestLogger(t *testing.T) {
	t.Run("checks logs", func(t *testing.T) {
		handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			assert.Equal(t, "application/json; charset=utf-8", r.Header.Get("Content-Type"))
			body, err := io.ReadAll(r.Body)
			assert.NoError(t, err)
			assert.JSONEq(t, `{"msg":"ok"}`, string(body))
		})

		log, rec := logtest.New()

		ts := httptest.NewServer(Wrap(handler, RequestLogger(-1, log)))
		defer ts.Close()

		resp, err := http.Post(ts.URL, "application/json; charset=utf-8", strings.NewReader(`{"msg":"ok"}`))
		require.NoError(t, err)
		assert.Equal(t, http.StatusOK, resp.StatusCode)
		require.NoError(t, resp.Body.Close())

		require.Equal(t, 1, rec.Len())
		act := nested(rec.All()[0].Attrs, "request").(map[string]any)
		exp := map[string]any{
			"remote_addr": act["remote_addr"], // can't predict this
			"host":        strings.TrimPrefix(ts.URL, "http://"),
			"proto":       "HTTP/1.1",
			"method":      "POST",
			"url":         "/",
			"path":        "/",
			"query":       make(map[string]string),
			"header": map[string]string{
				"Accept-Encoding": "gzip",
				"Content-Length":  "12",
				"Content-Type":    "application/json; charset=utf-8",
				"User-Agent":      "Go-http-client/1.1",
			},
			"body": map[string]any{"msg": "ok"},
		}
		expJSON, _ := json.Marshal(exp)
		actJSON, err := json.Marshal(act)
		require.NoError(t, err)
		assert.JSONEq(t, string(expJSON), string(actJSON))
	})

	t.Run("checks not logging if log level is higher than DEBUG, but request info in context", func(t *testing.T) {
		log, rec := logtest.NewAt(slog.LevelInfo)

		ts := httptest.NewServer(http.NewServeMux())
		defer ts.Close()

		handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			assert.Equal(t, "application/json; charset=utf-8", r.Header.Get("Content-Type"))
			body, err := io.ReadAll(r.Body)
			assert.NoError(t, err)
			assert.JSONEq(t, `{"msg":"ok"}`, string(body))

			attrs := slogx.ContextAttrs(r.Context())
			assert.Len(t, attrs, 1)
			assert.Equal(t, "request", attrs[0].Key)
			// materialize the stored request attr into a nested map via the recorder
			matLog, matRec := logtest.New()
			matLog.LogAttrs(r.Context(), slog.LevelInfo, "x", attrs[0])
			act := matRec.All()[0].Attrs["request"].(map[string]any)
			exp := map[string]any{
				"remote_addr": act["remote_addr"], // can't predict this
				"host":        strings.TrimPrefix(ts.URL, "http://"),
				"proto":       "HTTP/1.1",
				"method":      "POST",
				"url":         "/",
				"path":        "/",
				"query":       make(map[string]string),
				"header": map[string]string{
					"Accept-Encoding": "gzip",
					"Content-Length":  "12",
					"Content-Type":    "application/json; charset=utf-8",
					"User-Agent":      "Go-http-client/1.1",
				},
				"body": json.RawMessage(`{"msg":"ok"}`),
			}
			assert.Equal(t, exp, act)
		})

		ts.Config.Handler = Wrap(handler, RequestLogger(-1, log))

		resp, err := http.Post(ts.URL, "application/json; charset=utf-8", strings.NewReader(`{"msg":"ok"}`))
		require.NoError(t, err)
		assert.Equal(t, http.StatusOK, resp.StatusCode)
		require.NoError(t, resp.Body.Close())

		require.Equal(t, 0, rec.Len())
	})

	t.Run("checks float overflow in log message", func(t *testing.T) {
		handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			assert.Equal(t, "application/json; charset=utf-8", r.Header.Get("Content-Type"))
			body, err := io.ReadAll(r.Body)
			assert.NoError(t, err)
			assert.Equal(t, `{"number":17238050501001102002}`, string(body))
		})

		log, rec := logtest.New()

		ts := httptest.NewServer(Wrap(handler, RequestLogger(-1, log)))
		defer ts.Close()

		resp, err := http.Post(ts.URL, "application/json; charset=utf-8", strings.NewReader(`{"number":17238050501001102002}`))
		require.NoError(t, err)
		assert.Equal(t, http.StatusOK, resp.StatusCode)
		require.NoError(t, resp.Body.Close())

		require.Len(t, rec.All(), 1)

		entry := rec.All()[0]
		assert.Equal(t, "Received request", entry.Message)

		// the JSON body is preserved verbatim as json.RawMessage, so a large
		// integer is not truncated to a float
		req := entry.Attrs["request"].(map[string]any)
		body := req["body"].(json.RawMessage)
		assert.JSONEq(t, `{"number":17238050501001102002}`, string(body))
	})
}

func BenchmarkJSONValidate(b *testing.B) {
	data := []byte(`
{
    "xluzxlnumh": "pavmoqohke",
    "efyanrssnq": "vkqymizmat",
    "tlktfugxve": "tdoivnzwhw",
    "fftydfbsaw": "zfhctvruib",
    "ggnklelrjq": "hpwootfzaf",
    "iuefgexaic": "whspbyhult",
    "ayjxuiuvbp": "zfkycbhmbc",
    "kbqxemglml": "amlghmyzbn",
    "qpgnkkijiq": "leseonyqrg",
    "fpnfscchby": "fglaxzidei",
    "ptpezrwwxg": "xraecmgfir",
    "sxvzmpkadj": "vkglddyusv",
    "jgkkhdnaat": "inklvesvjr",
    "uslnijqose": "cvlsekzhma",
    "lisoeappcu": "vmtsllzucu",
    "bflntkjqkn": "ekcvllgjnw",
    "rwkptuigfo": "xkpurxxrmf",
    "wvnusvqhan": "jnpdhrmnny",
    "hehddljdsm": "hakofwsenx",
    "vkxvhnpapm": "actntpbzkz"
}
`)

	for b.Loop() {
		json.Valid(data)
	}
}

func BenchmarkResponseLogger(b *testing.B) {
	req, err := http.NewRequest(http.MethodGet, "http://localhost", http.NoBody)
	require.NoError(b, err)

	data := make([]byte, 32*1024)

	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		w.Write(data)
	})

	log := slog.New(slog.NewJSONHandler(io.Discard, &slog.HandlerOptions{Level: slog.LevelDebug}))
	wrappedHandler := ResponseLogger(2000, log)(handler)

	for range b.N {
		rr := httptest.NewRecorder()
		wrappedHandler.ServeHTTP(rr, req)
	}
}

func TestLoggerWithoutContextAwareHandler(t *testing.T) {
	// With a plain handler each line carries only its own attributes: the
	// response line does not repeat the request info — cross-line context
	// enrichment is the application's opt-in via slogx.NewHandler.
	log, rec := logtest.New()

	ts := httptest.NewServer(Wrap(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
	}), Logger(-1, log)))
	defer ts.Close()

	resp, err := http.Get(ts.URL)
	require.NoError(t, err)
	require.NoError(t, resp.Body.Close())

	require.Len(t, rec.All(), 2)

	reqLine := rec.All()[0]
	assert.Equal(t, "Received request", reqLine.Message)
	_, ok := reqLine.Attr("request")
	assert.True(t, ok, "the request line carries its own request info explicitly")

	respLine := rec.All()[1]
	assert.Equal(t, "Generated response", respLine.Message)
	_, ok = respLine.Attr("request")
	assert.False(t, ok, "cross-line context attributes require a context-aware handler")
}

func TestResponseLogRecordersOutOfRangeNegativeLimit(t *testing.T) {
	middlewares := map[string]func(int, *slog.Logger) func(http.Handler) http.Handler{
		"ResponseLogger": ResponseLogger,
		"ResponseDumper": ResponseDumper,
	}

	for name, mw := range middlewares {
		t.Run(name, func(t *testing.T) {
			handler := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				_, err := w.Write([]byte("hello"))
				assert.NoError(t, err)
			})

			log, _ := logtest.New()
			rec := httptest.NewRecorder()

			// the documented contract: any negative limit but -1 behaves like 0
			require.NotPanics(t, func() {
				mw(-2, log)(handler).ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/", http.NoBody))
			})
			assert.Equal(t, "hello", rec.Body.String())
		})
	}
}

func TestResponseLogRecordersDoNotMutateClientHeaders(t *testing.T) {
	middlewares := map[string]func(int, *slog.Logger) func(http.Handler) http.Handler{
		"ResponseLogger": ResponseLogger,
		"ResponseDumper": ResponseDumper,
	}

	for name, mw := range middlewares {
		t.Run(name, func(t *testing.T) {
			handler := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				_, err := w.Write([]byte("hello"))
				assert.NoError(t, err)
			})

			log, logs := logtest.New()
			rec := httptest.NewRecorder()

			mw(-1, log)(handler).ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/", http.NoBody))

			require.NotEmpty(t, logs.All(), "the log record must be emitted")
			assert.Empty(t, rec.Header().Get("Content-Length"),
				"the imitated Content-Length must stay in the log record, not reach the client")
			assert.Empty(t, rec.Header().Get("Content-Type"),
				"the sniffed Content-Type must stay in the log record, not reach the client")
		})
	}
}

func TestResponseLoggerPanickingHandlerStillLogged(t *testing.T) {
	log, logs := logtest.New()

	handler := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte("partial"))
		panic("handler exploded")
	})

	require.Panics(t, func() {
		ResponseLogger(-1, log)(handler).ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "/", http.NoBody))
	}, "the panic must keep unwinding to Recoverer")

	entries := logs.FilterMessage("Generated response")
	require.Len(t, entries, 1, "the response record must be emitted despite the panic")
	assert.Equal(t, slog.LevelError, entries[0].Level)
	assert.Equal(t, true, entries[0].Attrs["panicked"])
}
