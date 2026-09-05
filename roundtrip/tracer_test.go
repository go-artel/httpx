package roundtrip

import (
	"context"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"testing"

	"github.com/go-artel/slogx"
	"github.com/go-artel/slogx/logtest"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/propagation"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/sdk/trace/tracetest"
	"go.opentelemetry.io/otel/trace"
)

func TestTracer(t *testing.T) {
	t.Run("checks propagation", func(t *testing.T) {
		prop := propagation.TraceContext{}
		tracerProvider := sdktrace.NewTracerProvider(
			sdktrace.WithSampler(sdktrace.AlwaysSample()),
			sdktrace.WithSyncer(tracetest.NewNoopExporter()),
		)
		opts := []TracerOption{
			WithTracerProvider(tracerProvider),
			WithPropagators(prop),
		}

		ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			assert.Contains(t, r.Header.Get("traceparent"), "00-0af7651916cd43dd8448eb211c80319c-")
			w.WriteHeader(http.StatusOK)
		}))
		defer ts.Close()

		ctx := prop.Extract(t.Context(), propagation.HeaderCarrier(http.Header{"Traceparent": []string{"00-0af7651916cd43dd8448eb211c80319c-b7ad6b7169203331-01"}})) //nolint:lll // it's a test
		spanCtx := trace.SpanContextFromContext(ctx)
		require.True(t, spanCtx.IsValid())
		require.Equal(t, "0af7651916cd43dd8448eb211c80319c", spanCtx.TraceID().String())

		req, err := http.NewRequestWithContext(ctx, http.MethodGet, ts.URL, http.NoBody)
		require.NoError(t, err)
		resp, err := Tracer(opts...)(http.DefaultTransport).RoundTrip(req)
		require.NoError(t, err)
		require.NoError(t, resp.Body.Close())
		require.Equal(t, http.StatusOK, resp.StatusCode)
	})

	t.Run("checks spans", func(t *testing.T) {
		exporter := tracetest.NewInMemoryExporter()
		prop := propagation.TraceContext{}
		tracerProvider := sdktrace.NewTracerProvider(
			sdktrace.WithSampler(sdktrace.AlwaysSample()),
			sdktrace.WithSyncer(exporter),
		)
		opts := []TracerOption{
			WithTracerProvider(tracerProvider),
			WithPropagators(prop),
		}

		var peerPort int
		ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			assert.Contains(t, r.Header.Get("traceparent"), "00-0af7651916cd43dd8448eb211c80319c-")
			p, err := strconv.Atoi(r.Host[strings.LastIndex(r.Host, ":")+1:])
			assert.NoError(t, err)
			peerPort = p

			w.WriteHeader(http.StatusBadRequest)
			w.Write([]byte("hello world"))
		}))

		defer ts.Close()

		ctx := prop.Extract(t.Context(), propagation.HeaderCarrier(http.Header{"Traceparent": []string{"00-0af7651916cd43dd8448eb211c80319c-b7ad6b7169203331-01"}})) //nolint:lll // it's a test
		spanCtx := trace.SpanContextFromContext(ctx)
		require.True(t, spanCtx.IsValid())
		require.Equal(t, "0af7651916cd43dd8448eb211c80319c", spanCtx.TraceID().String())

		req, err := http.NewRequestWithContext(ctx, http.MethodGet, ts.URL, http.NoBody)
		require.NoError(t, err)
		resp, err := Tracer(opts...)(http.DefaultTransport).RoundTrip(req)
		require.NoError(t, err)

		body, err := io.ReadAll(resp.Body)
		require.NoError(t, err)
		require.NoError(t, resp.Body.Close())
		require.Equal(t, "hello world", string(body))
		require.Equal(t, 400, resp.StatusCode)

		spans := exporter.GetSpans()
		require.Len(t, spans, 1)

		span := spans[0]
		assert.Equal(t, "HTTP GET", span.Name)
		assert.Equal(t, trace.SpanKindClient, span.SpanKind)

		exp := []attribute.KeyValue{
			attribute.Key("http.request.method").String("GET"),
			attribute.Key("url.full").String(ts.URL),
			attribute.Key("server.address").String("127.0.0.1"),
			attribute.Key("server.port").Int(peerPort),
			attribute.Key("network.protocol.version").String("1.1"),
			attribute.Key("http.response.status_code").Int(400),
			attribute.Key("error.type").String("400"),
		}
		assert.ElementsMatch(t, exp, span.Attributes)
	})

	t.Run("trace correlation via slogx extractor", func(t *testing.T) {
		prop := propagation.TraceContext{}
		tracerProvider := sdktrace.NewTracerProvider(
			sdktrace.WithSampler(sdktrace.AlwaysSample()),
			sdktrace.WithSyncer(tracetest.NewNoopExporter()),
		)
		opts := []TracerOption{
			WithTracerProvider(tracerProvider),
			WithPropagators(prop),
		}

		// Tracer stamps nothing into the log context — correlation is the
		// extractor's job, reading the live client span at Handle time.
		base, logs := logtest.New()
		log := slog.New(slogx.NewHandler(base.Handler(), slogx.WithExtractor(traceFields)))

		mdw := Func(func(r *http.Request) (*http.Response, error) {
			log.InfoContext(r.Context(), "test")
			require.Len(t, logs.All(), 1)
			entry := logs.All()[0]
			assert.Equal(t, "test", entry.Message)
			assert.Equal(t, "0af7651916cd43dd8448eb211c80319c", entry.Attrs["trace_id"])
			spanID, ok := entry.Attr("span_id")
			assert.True(t, ok)
			assert.NotEqual(t, "b7ad6b7169203331", spanID, "the extractor sees the client span, not the propagated parent")

			return &http.Response{StatusCode: http.StatusOK}, nil
		})

		ctx := prop.Extract(t.Context(), propagation.HeaderCarrier(http.Header{"Traceparent": []string{"00-0af7651916cd43dd8448eb211c80319c-b7ad6b7169203331-01"}})) //nolint:lll // it's a test
		spanCtx := trace.SpanContextFromContext(ctx)
		require.True(t, spanCtx.IsValid())
		require.Equal(t, "0af7651916cd43dd8448eb211c80319c", spanCtx.TraceID().String())

		req, err := http.NewRequestWithContext(ctx, http.MethodGet, "", http.NoBody)
		require.NoError(t, err)
		resp, err := Tracer(opts...)(mdw).RoundTrip(req)
		require.NoError(t, err)
		require.NoError(t, resp.Body.Close())
		require.Equal(t, http.StatusOK, resp.StatusCode)
	})

	t.Run("checks protocol switch", func(t *testing.T) {
		// Simulate a "101 Switching Protocols" response from the test server.
		response := []byte(strings.Join([]string{
			"HTTP/1.1 101 Switching Protocols",
			"Upgrade: WebSocket",
			"Connection: Upgrade",
			"", "", // Needed for extra CRLF.
		}, "\r\n"))

		ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			conn, buf, err := w.(http.Hijacker).Hijack()
			assert.NoError(t, err)

			_, err = buf.Write(response)
			assert.NoError(t, err)
			assert.NoError(t, buf.Flush())
			assert.NoError(t, conn.Close())
		}))
		defer ts.Close()

		ctx := t.Context()
		r, err := http.NewRequestWithContext(ctx, http.MethodGet, ts.URL, http.NoBody)
		require.NoError(t, err)

		c := http.Client{Transport: Tracer()(http.DefaultTransport)}
		res, err := c.Do(r)
		require.NoError(t, err)
		require.NoError(t, res.Body.Close())

		assert.Implements(t, (*io.ReadWriteCloser)(nil), res.Body, "invalid body returned for protocol switch")
	})

	t.Run("checks origin request not modify", func(t *testing.T) {
		prop := propagation.TraceContext{}

		ctx := t.Context()
		sc := trace.NewSpanContext(trace.SpanContextConfig{
			TraceID: trace.TraceID{0x01},
			SpanID:  trace.SpanID{0x01},
		})
		ctx = trace.ContextWithRemoteSpanContext(ctx, sc)

		ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			w.WriteHeader(http.StatusOK)
		}))
		defer ts.Close()

		r, err := http.NewRequestWithContext(ctx, http.MethodGet, ts.URL, http.NoBody)
		require.NoError(t, err)

		expectedRequest := r.Clone(r.Context())

		c := http.Client{Transport: Tracer(WithPropagators(prop))(http.DefaultTransport)}
		res, err := c.Do(r)
		require.NoError(t, err)
		require.NoError(t, res.Body.Close())

		assert.Equal(t, expectedRequest, r)
	})
}

// traceFields is the extractor an application installs to correlate logs with
// the active span; the middleware itself stamps nothing.
func traceFields(ctx context.Context) []slog.Attr {
	sc := trace.SpanContextFromContext(ctx)
	if !sc.IsValid() {
		return nil
	}

	return []slog.Attr{
		slog.String("trace_id", sc.TraceID().String()),
		slog.String("span_id", sc.SpanID().String()),
	}
}

func TestTracerNilHeader(t *testing.T) {
	tracerProvider := sdktrace.NewTracerProvider(
		sdktrace.WithSampler(sdktrace.AlwaysSample()),
		sdktrace.WithSyncer(tracetest.NewNoopExporter()),
	)
	defer tracerProvider.Shutdown(t.Context())

	var got http.Header
	next := Func(func(req *http.Request) (*http.Response, error) {
		got = req.Header
		return &http.Response{StatusCode: http.StatusOK, Body: http.NoBody}, nil
	})

	u, err := url.Parse("http://example.com/")
	require.NoError(t, err)

	// a hand-built request: http.Client fills Header in, direct RoundTrip
	// callers do not, and the propagator must not panic on the nil map
	req := (&http.Request{Method: http.MethodGet, URL: u, Host: u.Host}).WithContext(t.Context())

	rt := Tracer(WithTracerProvider(tracerProvider), WithPropagators(propagation.TraceContext{}))(next)
	resp, err := rt.RoundTrip(req)
	require.NoError(t, err)
	require.NoError(t, resp.Body.Close())

	assert.NotEmpty(t, got.Get("traceparent"))
}
