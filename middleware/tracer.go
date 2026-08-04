package middleware

import (
	"errors"
	"io"
	"net/http"

	"github.com/go-artel/httpx"
	"github.com/go-artel/httpx/internal/semconv"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/codes"
	"go.opentelemetry.io/otel/propagation"
	otelsemconv "go.opentelemetry.io/otel/semconv/v1.41.0"
	"go.opentelemetry.io/otel/trace"
)

type tracerConfig struct {
	tracerProvider   trace.TracerProvider
	propagators      propagation.TextMapPropagator
	spanStartOptions []trace.SpanStartOption
	publicEndpoint   bool
}

// TracerOption configures the Tracer middleware.
type TracerOption func(*tracerConfig)

// WithPropagators configures specific propagators. If this option isn't
// specified or ps is nil, the global otel.GetTextMapPropagator() is used.
func WithPropagators(ps propagation.TextMapPropagator) TracerOption {
	return func(c *tracerConfig) {
		if ps != nil {
			c.propagators = ps
		}
	}
}

// WithSpanOptions configures an additional set of
// trace.SpanOptions, which are applied to each new span.
// Default is to use the server span kind.
func WithSpanOptions(opts ...trace.SpanStartOption) TracerOption {
	return func(c *tracerConfig) {
		c.spanStartOptions = append(c.spanStartOptions, opts...)
	}
}

// WithTracerProvider specifies a tracer provider to use for creating a tracer.
// If none is specified, the global provider is used.
// Can't be nil, as it would mean that no spans are created.
// Default is otel.GetTracerProvider().
func WithTracerProvider(provider trace.TracerProvider) TracerOption {
	return func(cfg *tracerConfig) {
		if provider != nil {
			cfg.tracerProvider = provider
		}
	}
}

// WithPublicEndpoint configures the Handler to link the span with an incoming
// span context. If this option is not provided, then the association is a child
// association instead of a link.
func WithPublicEndpoint() TracerOption {
	return func(c *tracerConfig) {
		c.publicEndpoint = true
	}
}

// Tracer is a middleware handler that uses the OpenTelemetry API for
// distributed tracing.
// The design of this function is inspired by the "go.opentelemetry.io/contrib/instrumentation/net/http/otelhttp"
func Tracer(opts ...TracerOption) func(http.Handler) http.Handler {
	cfg := tracerConfig{
		propagators:      otel.GetTextMapPropagator(),
		spanStartOptions: []trace.SpanStartOption{trace.WithSpanKind(trace.SpanKindServer)},
		tracerProvider:   otel.GetTracerProvider(),
	}

	for _, opt := range opts {
		opt(&cfg)
	}

	tracer := cfg.tracerProvider.Tracer(instrumentationName)

	return func(next http.Handler) http.Handler {
		fn := func(w http.ResponseWriter, r *http.Request) {
			ctx := cfg.propagators.Extract(r.Context(), propagation.HeaderCarrier(r.Header))
			spanOpts := []trace.SpanStartOption{
				trace.WithAttributes(semconv.ServerRequestAttrs(r)...),
			}

			spanOpts = append(spanOpts, cfg.spanStartOptions...)

			if cfg.publicEndpoint {
				spanOpts = append(spanOpts, trace.WithNewRoot())
				// Linking incoming span context if any for public endpoint.
				if s := trace.SpanContextFromContext(ctx); s.IsValid() && s.IsRemote() {
					spanOpts = append(spanOpts, trace.WithLinks(trace.Link{SpanContext: s}))
				}
			}

			ctx, span := tracer.Start(ctx, "http_request", spanOpts...)

			bw := newBodyWrapper(r)
			wrw := httpx.NewWrapResponseWriter(w, r.ProtoMajor)

			// the span is completed in a defer so a panicking handler still
			// produces one; the panic itself keeps unwinding to Recoverer
			// wherever it sits in the chain
			completed := false
			defer func() { endSpan(span, bw, wrw, completed) }()

			next.ServeHTTP(wrw, r.WithContext(ctx))

			completed = true
		}

		return http.HandlerFunc(fn)
	}
}

// endSpan completes the request span from what the body and writer wrappers
// observed; completed is false when the handler panicked instead of returning.
func endSpan(span trace.Span, bw *bodyWrapper, wrw httpx.WrapResponseWriter, completed bool) {
	defer span.End()

	attributes := make([]attribute.KeyValue, 0, 1)

	// body wrapper
	if read := bw.bytes; read > 0 {
		attributes = append(attributes, otelsemconv.HTTPRequestBodySize(read))
	}

	if rerr := bw.err; rerr != nil && !errors.Is(rerr, io.EOF) {
		attributes = append(attributes, attribute.Key("http.read_error").String(rerr.Error()))
	}

	// wrap response writer
	if wrote := wrw.BytesWritten(); wrote > 0 {
		attributes = append(attributes, otelsemconv.HTTPResponseBodySize(wrote))
	}

	if werr := wrw.Error(); werr != nil && !errors.Is(werr, io.EOF) {
		attributes = append(attributes, attribute.Key("http.write_error").String(werr.Error()))
	}

	if status := wrw.Status(); status > 0 && (completed || wrw.Written()) {
		attributes = append(attributes, otelsemconv.HTTPResponseStatusCode(status))
	}

	if !completed {
		span.SetStatus(codes.Error, "panic while handling the request")
	} else if status := wrw.Status(); status > 0 {
		span.SetStatus(semconv.ServerStatus(status))
	}

	span.SetAttributes(attributes...)
}

var _ io.ReadCloser = &bodyWrapper{}

type bodyWrapper struct {
	io.ReadCloser

	bytes int
	err   error
}

func newBodyWrapper(r *http.Request) *bodyWrapper {
	// if request body is nil or NoBody, we don't want to mutate the body as it
	// will affect the identity of it in an unforeseeable way because we assert
	// ReadCloser fulfills a certain interface and it is indeed nil or NoBody.
	res := new(bodyWrapper)
	if r.Body != nil && r.Body != http.NoBody {
		res.ReadCloser = r.Body
		r.Body = res
	}

	return res
}

func (w *bodyWrapper) Read(b []byte) (int, error) {
	n, err := w.ReadCloser.Read(b)
	w.bytes += n
	w.err = err

	return n, err
}

func (w *bodyWrapper) Close() error {
	return w.ReadCloser.Close()
}
