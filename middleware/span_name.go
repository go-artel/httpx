package middleware

import (
	"net/http"

	otelsemconv "go.opentelemetry.io/otel/semconv/v1.41.0"
	"go.opentelemetry.io/otel/trace"
)

// SpanName is a middleware handler that change request's context span name.
func SpanName(name string) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		fn := func(w http.ResponseWriter, r *http.Request) {
			span := trace.SpanFromContext(r.Context())
			span.SetAttributes(otelsemconv.HTTPRoute(name))
			span.SetName(name)

			next.ServeHTTP(w, r)
		}

		return http.HandlerFunc(fn)
	}
}
