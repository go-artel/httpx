package middleware

import (
	"context"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/go-artel/slogx"
	"github.com/go-artel/slogx/logtest"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/codes"
	"go.opentelemetry.io/otel/propagation"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/sdk/trace/tracetest"
	"go.opentelemetry.io/otel/trace"
)

func TestTracer(t *testing.T) {
	t.Run("checks propagation", func(t *testing.T) {
		tracerProvider := sdktrace.NewTracerProvider(
			sdktrace.WithSampler(sdktrace.AlwaysSample()),
			sdktrace.WithSyncer(tracetest.NewNoopExporter()),
		)

		handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			span := trace.SpanFromContext(r.Context())
			spanCtx := span.SpanContext()
			assert.True(t, spanCtx.IsValid())
			assert.Equal(t, "0af7651916cd43dd8448eb211c80319c", spanCtx.TraceID().String())
		})

		wrappedHandler := Wrap(
			handler,
			Tracer(
				WithTracerProvider(tracerProvider),
				WithPropagators(propagation.TraceContext{}),
			),
		)

		rr := httptest.NewRecorder()
		req, err := http.NewRequest(http.MethodGet, "/", http.NoBody)
		require.NoError(t, err)
		req.Header.Set("traceparent", "00-0af7651916cd43dd8448eb211c80319c-b7ad6b7169203331-01")
		wrappedHandler.ServeHTTP(rr, req)
	})

	t.Run("checks spans", func(t *testing.T) {
		exporter := tracetest.NewInMemoryExporter()

		tracerProvider := sdktrace.NewTracerProvider(
			sdktrace.WithSampler(sdktrace.AlwaysSample()),
			sdktrace.WithSyncer(exporter),
		)

		handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusBadRequest)
			w.Write([]byte("hello world"))
		})

		wrappedHandler := Wrap(
			handler,
			Tracer(
				WithTracerProvider(tracerProvider),
				WithPropagators(propagation.TraceContext{}),
			),
		)

		rr := httptest.NewRecorder()
		req, err := http.NewRequest(http.MethodGet, "/", http.NoBody)
		require.NoError(t, err)
		req.Header.Set("traceparent", "00-0af7651916cd43dd8448eb211c80319c-b7ad6b7169203331-01")
		wrappedHandler.ServeHTTP(rr, req)

		spans := exporter.GetSpans()
		require.Len(t, spans, 1)

		span := spans[0]
		assert.Equal(t, "http_request", span.Name)
		assert.Equal(t, trace.SpanKindServer, span.SpanKind)

		exp := []attribute.KeyValue{
			attribute.Key("http.request.method").String("GET"),
			attribute.Key("url.path").String("/"),
			attribute.Key("url.scheme").String("http"),
			attribute.Key("network.protocol.version").String("1.1"),
			attribute.Key("server.address").String(""),
			attribute.Key("http.response.status_code").Int(400),
			attribute.Key("http.response.body.size").Int(11),
		}
		assert.ElementsMatch(t, exp, span.Attributes)
		// A 4xx is the client's fault: per the OTel conventions the server span
		// status stays unset rather than being marked an error.
		assert.Equal(t, codes.Unset, span.Status.Code)
	})

	t.Run("checks wrapping of quest body and response writer", func(t *testing.T) {
		testCases := []struct {
			name               string
			handler            func(*testing.T) http.Handler
			requestBody        io.Reader
			expectedStatusCode int
		}{
			{
				name: "implements flusher",
				handler: func(t *testing.T) http.Handler {
					return Tracer()(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
						assert.Implements(t, (*http.Flusher)(nil), w)
					}))
				},
				expectedStatusCode: http.StatusOK,
			},
			{
				name: "succeeds",
				handler: func(t *testing.T) http.Handler {
					return Tracer()(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
						assert.NotNil(t, r.Body)

						b, err := io.ReadAll(r.Body)
						assert.NoError(t, err)
						assert.Equal(t, "hello world", string(b))
					}))
				},
				requestBody:        strings.NewReader("hello world"),
				expectedStatusCode: http.StatusOK,
			},
			{
				name: "succeeds with a nil body",
				handler: func(t *testing.T) http.Handler {
					return Tracer()(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
						assert.Nil(t, r.Body)
					}))
				},
				expectedStatusCode: http.StatusOK,
			},
			{
				name: "succeeds with an http.NoBody",
				handler: func(t *testing.T) http.Handler {
					return Tracer()(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
						assert.Equal(t, http.NoBody, r.Body)
					}))
				},
				requestBody:        http.NoBody,
				expectedStatusCode: http.StatusOK,
			},
		}
		for _, tc := range testCases {
			t.Run(tc.name, func(t *testing.T) {
				r, err := http.NewRequest(http.MethodGet, "http://localhost/", tc.requestBody)
				require.NoError(t, err)

				rr := httptest.NewRecorder()
				tc.handler(t).ServeHTTP(rr, r)
				assert.Equal(t, tc.expectedStatusCode, rr.Result().StatusCode)
			})
		}
	})

	t.Run("trace correlation via slogx extractor", func(t *testing.T) {
		tracerProvider := sdktrace.NewTracerProvider(
			sdktrace.WithSampler(sdktrace.AlwaysSample()),
			sdktrace.WithBatcher(tracetest.NewNoopExporter()),
		)

		// Tracer stamps nothing into the log context — correlation is the
		// extractor's job, reading the live span at Handle time.
		base, rec := logtest.New()
		log := slog.New(slogx.NewHandler(base.Handler(), slogx.WithExtractor(traceFields)))

		handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			log.InfoContext(r.Context(), "test")
			if !assert.Equal(t, 1, rec.Len()) {
				return
			}
			entry := rec.All()[0]
			assert.Equal(t, "test", entry.Message)
			assert.Equal(t, "0af7651916cd43dd8448eb211c80319c", entry.Attrs["trace_id"])
			spanID, ok := entry.Attr("span_id")
			assert.True(t, ok)
			assert.NotEqual(t, "b7ad6b7169203331", spanID, "the extractor sees the server span, not the propagated parent")
		})

		wrappedHandler := Wrap(
			handler,
			Tracer(
				WithTracerProvider(tracerProvider),
				WithPropagators(propagation.TraceContext{}),
			),
		)

		rr := httptest.NewRecorder()
		req, err := http.NewRequest(http.MethodGet, "/", http.NoBody)
		require.NoError(t, err)
		req.Header.Set("traceparent", "00-0af7651916cd43dd8448eb211c80319c-b7ad6b7169203331-01")
		wrappedHandler.ServeHTTP(rr, req)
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

func TestTracerWithNilPropagators(t *testing.T) {
	handler := Tracer(WithPropagators(nil))(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))

	req := httptest.NewRequest(http.MethodGet, "http://localhost/", http.NoBody)
	rec := httptest.NewRecorder()

	require.NotPanics(t, func() { handler.ServeHTTP(rec, req) })
	assert.Equal(t, http.StatusOK, rec.Code)
}

func TestTracerPanickingHandlerStillProducesSpan(t *testing.T) {
	exporter := tracetest.NewInMemoryExporter()
	tracerProvider := sdktrace.NewTracerProvider(
		sdktrace.WithSampler(sdktrace.AlwaysSample()),
		sdktrace.WithSyncer(exporter),
	)

	handler := http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
		panic("handler exploded")
	})

	wrapped := Tracer(WithTracerProvider(tracerProvider))(handler)

	require.Panics(t, func() {
		wrapped.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "/", http.NoBody))
	}, "the panic must keep unwinding to Recoverer")

	spans := exporter.GetSpans()
	require.Len(t, spans, 1, "the span must be completed despite the panic")
	assert.Equal(t, codes.Error, spans[0].Status.Code)
}
