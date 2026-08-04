// Package middleware provides composable net/http middleware for common
// server concerns: structured request/response logging, OpenTelemetry
// tracing and metrics, panic recovery, body size limits, throttling,
// timeouts, and more.
//
// Every middleware is a plain func(http.Handler) http.Handler, so it works
// with the standard library http.ServeMux and any compatible router.
// Use Wrap to apply a chain to a handler; the first middleware in the list
// is the outermost:
//
//	handler := middleware.Wrap(mux,
//		middleware.RealIP,
//		middleware.Heartbeat("/healthz"),
//		middleware.Tracer(),
//		middleware.AccessLogger(log),
//		middleware.Recoverer(log),
//	)
//
//	http.ListenAndServe(":8080", handler)
//
// The observability middlewares (Tracer, Meter, AccessLogger, Logger, Dumper,
// WriteErrorLogger) emit their telemetry in a defer, so a panicking handler
// still produces a span and log lines (marked panicked=true, at error level)
// no matter where Recoverer sits in the chain. Keeping Recoverer innermost is
// still recommended: then the 500 it writes is visible to the loggers around
// it.
package middleware
