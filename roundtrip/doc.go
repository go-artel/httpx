// Package roundtrip provides composable http.RoundTripper middleware for
// common HTTP client concerns: retries with backoff, structured
// request/response logging, OpenTelemetry tracing, rate limiting,
// throttling, timeouts, and response body size limits. Func adapts an
// ordinary function to http.RoundTripper, and Hook invokes callbacks
// before and after a round trip without writing a full wrapper.
//
// Every middleware is a plain func(http.RoundTripper) http.RoundTripper.
// Use Wrap to apply a chain to a transport; the first middleware in the
// list is the outermost:
//
//	client := &http.Client{
//		Timeout: 10 * time.Second,
//		Transport: roundtrip.Wrap(http.DefaultTransport,
//			roundtrip.Retry(),
//			roundtrip.Tracer(),
//			roundtrip.Logger(1024, log),
//		),
//	}
package roundtrip
