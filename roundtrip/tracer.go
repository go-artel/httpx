package roundtrip

import (
	"io"
	"net/http"

	"github.com/go-artel/httpx/internal/semconv"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/codes"
	"go.opentelemetry.io/otel/propagation"
	"go.opentelemetry.io/otel/trace"
)

const instrumentationName = "https://github.com/go-artel/httpx/roundtrip"

type tracerConfig struct {
	tracerProvider    trace.TracerProvider
	propagators       propagation.TextMapPropagator
	spanStartOptions  []trace.SpanStartOption
	spanNameFormatter func(*http.Request) string
}

// TracerOption configures the Tracer middleware.
type TracerOption func(*tracerConfig)

// WithPropagators configures specific propagators. If this
// option isn't specified, then the global TextMapPropagator is used.
func WithPropagators(ps propagation.TextMapPropagator) TracerOption {
	return func(c *tracerConfig) {
		if ps != nil {
			c.propagators = ps
		}
	}
}

// WithSpanOptions configures an additional set of
// trace.SpanOptions, which are applied to each new span.
func WithSpanOptions(opts ...trace.SpanStartOption) TracerOption {
	return func(c *tracerConfig) {
		c.spanStartOptions = append(c.spanStartOptions, opts...)
	}
}

// WithTracerProvider specifies a tracer provider to use for creating a tracer.
// If none is specified, the global provider is used.
func WithTracerProvider(provider trace.TracerProvider) TracerOption {
	return func(cfg *tracerConfig) {
		if provider != nil {
			cfg.tracerProvider = provider
		}
	}
}

// WithSpanNameFormatter configures a function to format the span name.
func WithSpanNameFormatter(f func(*http.Request) string) TracerOption {
	return func(c *tracerConfig) {
		if f != nil {
			c.spanNameFormatter = f
		}
	}
}

// Tracer is a middleware handler that uses the OpenTelemetry API for
// distributed tracing.
// The design of this function is inspired by the "go.opentelemetry.io/contrib/instrumentation/net/http/otelhttp"
func Tracer(opts ...TracerOption) func(http.RoundTripper) http.RoundTripper {
	cfg := tracerConfig{
		propagators:       otel.GetTextMapPropagator(),
		spanStartOptions:  []trace.SpanStartOption{trace.WithSpanKind(trace.SpanKindClient)},
		spanNameFormatter: func(req *http.Request) string { return "HTTP " + req.Method },
	}

	for _, opt := range opts {
		opt(&cfg)
	}

	tracer := otel.GetTracerProvider().Tracer(instrumentationName)
	if cfg.tracerProvider != nil {
		tracer = cfg.tracerProvider.Tracer(instrumentationName)
	}

	return func(next http.RoundTripper) http.RoundTripper {
		fn := func(req *http.Request) (*http.Response, error) {
			spanOpts := append([]trace.SpanStartOption{}, cfg.spanStartOptions...)

			ctx := req.Context()
			ctx, span := tracer.Start(ctx, cfg.spanNameFormatter(req), spanOpts...)
			req = req.Clone(ctx) // According to RoundTripper spec, we shouldn't modify the origin request.

			// hand-built requests reach RoundTrip with a nil Header map
			if req.Header == nil {
				req.Header = make(http.Header)
			}
			span.SetAttributes(semconv.ClientRequestAttrs(req)...)
			cfg.propagators.Inject(ctx, propagation.HeaderCarrier(req.Header))

			res, err := next.RoundTrip(req)
			if err != nil {
				span.RecordError(err)
				span.SetStatus(codes.Error, err.Error())
				span.End()

				return res, err
			}

			span.SetAttributes(semconv.ClientResponseAttrs(res)...)
			span.SetStatus(semconv.ClientStatus(res.StatusCode))
			res.Body = newWrappedBody(span, res.Body)

			return res, err
		}

		return Func(fn)
	}
}

// newWrappedBody returns a new and appropriately scoped *wrappedBody as an
// io.ReadCloser. If the passed body implements io.Writer, the returned value
// will implement io.ReadWriteCloser.
func newWrappedBody(span trace.Span, body io.ReadCloser) io.ReadCloser {
	// The successful protocol switch responses will have a body that
	// implement an io.ReadWriteCloser. Ensure this interface type continues
	// to be satisfied if that is the case.
	if _, ok := body.(io.ReadWriteCloser); ok {
		return &wrappedBody{span: span, body: body}
	}

	// Remove the implementation of the io.ReadWriteCloser and only implement
	// the io.ReadCloser.
	return struct{ io.ReadCloser }{&wrappedBody{span: span, body: body}}
}

// wrappedBody is the response body type returned by the transport
// instrumentation to complete a span. Errors encountered when using the
// response body are recorded in span tracking the response.
//
// The span tracking the response is ended when this body is closed.
//
// If the response body implements the io.Writer interface (i.e. for
// successful protocol switches), the wrapped body also will.
type wrappedBody struct {
	span trace.Span
	body io.ReadCloser
}

var _ io.ReadWriteCloser = &wrappedBody{}

func (wb *wrappedBody) Write(p []byte) (int, error) {
	// This will not panic given the guard in newWrappedBody.
	n, err := wb.body.(io.Writer).Write(p) //nolint:errcheck // return err to caller
	if err != nil {
		wb.span.RecordError(err)
		wb.span.SetStatus(codes.Error, err.Error())
	}

	return n, err
}

func (wb *wrappedBody) Read(b []byte) (int, error) {
	// a nonconforming tripper may return no body; mirror Close's nil check
	// instead of panicking
	if wb.body == nil {
		wb.span.End()
		return 0, io.EOF
	}

	n, err := wb.body.Read(b)

	switch err {
	case nil:
		// nothing to do here but fall through to the return
	case io.EOF:
		wb.span.End()
	default:
		wb.span.RecordError(err)
		wb.span.SetStatus(codes.Error, err.Error())
	}

	return n, err
}

func (wb *wrappedBody) Close() error {
	wb.span.End()

	if wb.body != nil {
		return wb.body.Close()
	}

	return nil
}
