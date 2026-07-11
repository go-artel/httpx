// Package semconv maps HTTP requests and responses onto OpenTelemetry
// attributes and span statuses, following the stable HTTP semantic
// conventions (semconv v1.41.0).
//
// It is adapted from the otelhttp internal/semconv package, trimmed to the
// subset the httpx tracing middleware and round tripper actually use.
package semconv
