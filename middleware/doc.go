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
package middleware
