# httpx

[![CI](https://github.com/go-artel/httpx/actions/workflows/ci.yml/badge.svg)](https://github.com/go-artel/httpx/actions/workflows/ci.yml)
[![Coverage Status](https://coveralls.io/repos/github/go-artel/httpx/badge.svg?branch=main)](https://coveralls.io/github/go-artel/httpx?branch=main)
[![Go Reference](https://pkg.go.dev/badge/github.com/go-artel/httpx.svg)](https://pkg.go.dev/github.com/go-artel/httpx)
[![Go Report Card](https://goreportcard.com/badge/github.com/go-artel/httpx)](https://goreportcard.com/report/github.com/go-artel/httpx)
[![Go version](https://img.shields.io/github/go-mod/go-version/go-artel/httpx)](go.mod)
[![License: MIT](https://img.shields.io/badge/License-MIT-blue.svg)](LICENSE)

Composable middleware and utilities for `net/http` — servers and clients alike.
Structured logging, OpenTelemetry tracing and metrics, retries, rate limiting,
timeouts — all as plain `func(http.Handler) http.Handler` and
`func(http.RoundTripper) http.RoundTripper` decorators.

## Philosophy

- **Plain `net/http`.** Every server middleware is a standard
  `func(http.Handler) http.Handler`, so it works with `http.ServeMux` and any
  compatible router (chi, gorilla/mux, ...). No framework, no new handler
  type, no router dependency.
- **The client is not an afterthought.** The same concerns — logging, tracing,
  limits, retries — are available symmetrically for `http.Client` as
  `http.RoundTripper` middleware.
- **Observability first.** Logging goes through `log/slog`, enriched from
  context via [slogx](https://github.com/go-artel/slogx) so cross-cutting
  fields attach to every line; tracing and metrics follow the OpenTelemetry
  semantic conventions, and log↔trace correlation plugs in as a
  `slogx.WithExtractor` (see Logging).
- **Lean dependencies.** Runtime dependencies are OpenTelemetry, slogx, and
  `golang.org/x` — no compression codecs, no metrics backends, nothing you
  didn't ask for.
- **Composable, removable.** `Wrap` applies a chain where the first middleware
  listed is the outermost. Each concern is one decorator — add or remove them
  one at a time.
- **Upgrade-safe.** Logging, metrics, and body-wrapping middleware detect
  WebSocket upgrade requests and handle them correctly, so one chain serves
  REST and WebSocket routes alike.

## Install

```bash
go get github.com/go-artel/httpx
```

Requires Go 1.25 or newer.

## Quick start

### Server

```go
package main

import (
	"log/slog"
	"net/http"
	"os"

	"github.com/go-artel/httpx/middleware"
	"github.com/go-artel/httpx/rest"
	"github.com/go-artel/slogx"
)

type EchoReq struct {
	Message string `json:"message"`
}

func main() {
	log := slog.New(slogx.NewHandler(slog.NewJSONHandler(os.Stdout, nil)))

	mux := http.NewServeMux()
	mux.HandleFunc("POST /echo", func(w http.ResponseWriter, r *http.Request) {
		var req EchoReq
		if err := rest.BindJSON(r, &req); err != nil {
			rest.RenderJSONWithStatus(w, http.StatusBadRequest, rest.JSON{"error": err.Error()})
			return
		}

		rest.RenderJSON(w, req)
	})

	handler := middleware.Wrap(mux,
		middleware.RealIP,                      // RemoteAddr from X-Forwarded-For & co.
		middleware.Heartbeat("/healthz"),       // GET /healthz -> 200 OK
		middleware.Tracer(),                    // OpenTelemetry server span per request
		middleware.MeterDefault("echo"),        // OpenTelemetry metrics: in-flight, duration
		middleware.AccessLogger(log),           // one structured log line per request
		middleware.Recoverer(log),              // recover panics -> 500, stack in the log
		middleware.BodySizeLimiter(1<<20, log), // reject request bodies over 1 MiB
	)

	if err := http.ListenAndServe(":8080", handler); err != nil {
		log.Error("server failed", slogx.Error(err))
		os.Exit(1)
	}
}
```

### Client

```go
client := &http.Client{
	Timeout: 30 * time.Second,
	Transport: roundtrip.Wrap(http.DefaultTransport,
		roundtrip.Retry(roundtrip.Retries(3)), // retry with jitter backoff
		roundtrip.RateLimiter(rate.NewLimiter(rate.Limit(50), 50)),
		roundtrip.Tracer(),          // OpenTelemetry client span, propagates trace headers
		roundtrip.Logger(1024, log), // log request/response, bodies up to 1 KiB
	),
}
```

## Packages

| Package                                  | What it holds                                                     |
| ---------------------------------------- | ----------------------------------------------------------------- |
| [`middleware`](#middleware--server-side) | `func(http.Handler) http.Handler` decorators                      |
| [`roundtrip`](#roundtrip--client-side)   | `func(http.RoundTripper) http.RoundTripper` decorators            |
| [`rest`](#rest--binding-and-rendering)   | Request binding and response rendering (JSON, XML, HTML)          |
| [`httpx`](#httpx--utilities)             | Request/response introspection, dumping, response writer wrapper  |

## `middleware` — server side

| Middleware | Purpose |
| ---------- | ------- |
| `Wrap` | Applies a middleware chain to a handler; the first listed is the outermost. |
| `AccessLogger` | One structured log line per request: method, URL, status, duration, user agent. |
| `Logger` / `RequestLogger` / `ResponseLogger` | Logs the full request and/or response — headers and body up to a size limit (`-1` = whole body, `0` = none). |
| `Dumper` / `RequestDumper` / `ResponseDumper` | Dumps the raw wire-format request/response into the log. |
| `Recoverer` | Recovers panics, logs the stack, responds `500`. |
| `Tracer` | OpenTelemetry server span per request (otelhttp-style); propagators, provider, and span options configurable. |
| `SpanName` | Sets the current span's name and `http.route` attribute — use per route. |
| `Meter` / `MeterDefault` | OpenTelemetry metrics per route: in-flight requests and request duration, for plain and upgraded connections. |
| `BodySizeLimiter` | Rejects request bodies over a limit with `413`. |
| `Throttler` | Caps concurrent in-flight requests; `503` over the cap. |
| `Timeout` | Adds a timeout to the request context. |
| `Heartbeat` | Liveness endpoint for load balancers and uptime checks. |
| `Profiler` | Mounts `net/http/pprof` under a prefix. |
| `RealIP` | Rewrites `RemoteAddr` from `CF-Connecting-IP` / `True-Client-IP` / `X-Real-IP` / `X-Forwarded-For`. Only safe behind a trusted proxy; prefer `RealIPFromHeaders` limited to the header your proxy sets. |
| `NoCache` | Sets response headers that prevent client and proxy caching. |
| `SetHeader` | Sets a static response header. |
| `GracefulConnectionUpgrader` | Graceful shutdown for upgraded (WebSocket) connections: on context cancel, waits for them to finish. |
| `WriteErrorLogger` | Logs errors that occur while writing the response. |

## `roundtrip` — client side

| Middleware | Purpose |
| ---------- | ------- |
| `Wrap` | Applies a middleware chain to a transport; the first listed is the outermost. |
| `Retry` | Retries with jitter backoff. Defaults: 3 attempts, 100ms wait, 2s max wait, retry on any error — all configurable via options. |
| `Timeout` | Adds a timeout to the round trip; cancels the request and closes the body on expiry. |
| `RateLimiter` | Blocks until a `golang.org/x/time/rate` limiter allows the request. |
| `Throttler` | Caps concurrent outgoing requests. |
| `Tracer` | OpenTelemetry client span per request; injects trace context into outgoing headers. |
| `Logger` / `RequestLogger` / `ResponseLogger` | Structured logs of the outgoing request / incoming response with bodies up to a size limit. |
| `Dumper` / `RequestDumper` / `ResponseDumper` | Raw wire-format dumps into the log. |
| `ResponseBodySizeLimiter` | Fails with `ErrResponseBodyTooLarge` when a response body exceeds the limit. |
| `RequestGetBodySetter` | Ensures `req.GetBody` is set (buffering when needed) so HTTP/2 retries after `GOAWAY` work. |
| `Hook` / `HookMerger` | Before/after callbacks around a round trip without writing a full wrapper. |
| `Func` | Adapter to use an ordinary function as an `http.RoundTripper`. |

## `rest` — binding and rendering

Binding decodes a request body into a struct and runs optional validation
functions. `Bind` dispatches on the parsed `Content-Type` media type
(`application/json`, `application/xml`, `text/xml`); `BindJSON` and
`BindXML` decode directly:

```go
validate := validator.New() // e.g. github.com/go-playground/validator

func handle(w http.ResponseWriter, r *http.Request) {
	var req CreateOrderReq
	if err := rest.BindJSON(r, &req, validate.StructCtx); err != nil {
		rest.RenderJSONWithStatus(w, http.StatusBadRequest, rest.JSON{"error": err.Error()})
		return
	}
	// ...
}
```

Rendering encodes the payload and sets the `Content-Type` header; the
`*WithStatus` variants also set a status code (the rest rely on net/http's
implicit 200): `RenderJSON`, `RenderJSONWithStatus`, `RenderJSONFromBytes`,
`RenderJSONWithHTML` (keeps HTML characters unescaped), and the `RenderXML*` /
`RenderHTML*` counterparts.

## `httpx` — utilities

The root package holds the building blocks the middleware are made of, usable
on their own:

- `ExtractRequestInfo` / `ExtractResponseInfo` — a structured snapshot of a
  request/response (method, URL, headers, body up to a limit) that implements
  `slog.LogValuer` and JSON marshaling; this is what the `Logger` middleware
  emits.
- `DumpRequest` / `DumpResponse` — wire-format dumps with a body size cap.
- `NewWrapResponseWriter` — an `http.ResponseWriter` proxy that records status
  code, bytes written, and the first write error, and can tee the body.
- `ExtractRealIP` — the client's real IP from proxy headers.
- `IsUpgradeRequest` — detects protocol upgrade requests (RFC 7230).
- `NewMIMEMatcher` — matches MIME types against patterns with wildcards
  (`text/*`, `*/json`), case-insensitively, ignoring parameters like
  `charset=utf-8`.

## Logging

Every middleware logs through the plain `*slog.Logger` you pass in — one
mechanism, `log.LogAttrs(ctx, ...)`, nothing else. Each line always carries its
own attributes (the request line its request info, the response line its
response info), with any logger.

Cross-cutting enrichment is the application's opt-in: install
[slogx](https://github.com/go-artel/slogx)`.NewHandler` on your logger and the
context does the rest — httpx stamps `request`/`request_dump`/`retry_attempt`
into the request context via `slogx.ContextWithAttrs`, so they attach to every
line logged under that context: httpx's own lines *and* your handler's. It
works no matter how many decorators wrap your handler — enrichment rides the
standard `Handle(ctx, record)` contract, not type detection. Without a
context-aware handler those context attributes simply stay off the lines.

`Tracer` follows the same rule: it puts the active span in the request context
and stamps nothing into the logs — correlation is a `slogx.WithExtractor` you
install once on your logger, which reads the live span at log time (so nested
client spans correlate too):

```go
log := slog.New(slogx.NewHandler(jsonHandler, slogx.WithExtractor(traceFields)))

// traceFields lives in your module.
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
```

A `POST /echo` handled by the quick-start server then logs roughly:

```json
{"level":"DEBUG","msg":"Received request","trace_id":"357570a3...","span_id":"b7ad6b71...","request":{"method":"POST","url":"/echo","header":{"Content-Type":"application/json"},"body":{"message":"hi"}}}
{"level":"DEBUG","msg":"Generated response","trace_id":"357570a3...","span_id":"b7ad6b71...","duration":"23µs","response":{"status_code":200,"body":{"message":"hi"}}}
{"level":"INFO","msg":"Request processed","trace_id":"357570a3...","span_id":"b7ad6b71...","method":"POST","url":"/echo","status_code":200,"duration":"82µs"}
```

`Logger` escalates the "Generated response" level with the status code — `4xx`
logs as `WARN`, `5xx` as `ERROR` — so failed exchanges surface without extra
configuration.

## License

[MIT](LICENSE)
