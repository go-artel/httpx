// Package httpx provides building blocks for net/http servers and clients:
// request/response dumping and structured request/response info for logging,
// client IP extraction, protocol upgrade detection, MIME type matching, and
// a response writer wrapper that records status code and bytes written.
//
// Subpackages build on it:
//   - middleware: func(http.Handler) http.Handler decorators for servers;
//   - roundtrip: func(http.RoundTripper) http.RoundTripper decorators for clients;
//   - rest: request binding and response rendering helpers (JSON, XML, HTML).
package httpx
