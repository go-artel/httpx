package middleware

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.opentelemetry.io/otel/propagation"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/sdk/trace/tracetest"
)

func TestSpanName(t *testing.T) {
	traceExporter := tracetest.NewInMemoryExporter()
	tracerProvider := sdktrace.NewTracerProvider(
		sdktrace.WithSampler(sdktrace.AlwaysSample()),
		sdktrace.WithSyncer(traceExporter),
	)

	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {})

	wrappedHandler := Wrap(
		handler,
		Tracer(
			WithTracerProvider(tracerProvider),
			WithPropagators(propagation.TraceContext{}),
		),
		SpanName("span_name"),
	)

	rr := httptest.NewRecorder()
	req, err := http.NewRequest(http.MethodGet, "/", http.NoBody)
	require.NoError(t, err)
	req.Header.Set("traceparent", "00-0af7651916cd43dd8448eb211c80319c-b7ad6b7169203331-01")
	wrappedHandler.ServeHTTP(rr, req)

	snapshots := traceExporter.GetSpans().Snapshots()
	require.Len(t, snapshots, 1)
	assert.Equal(t, "span_name", snapshots[0].Name())
}
