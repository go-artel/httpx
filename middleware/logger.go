package middleware

import (
	"bytes"
	"log/slog"
	"net/http"
	"strconv"
	"time"

	"github.com/go-artel/httpx"
	"github.com/go-artel/slogx"
)

// Logger is a middleware handler that logs in structured format the request and the response.
// maxBodySize controls only the body part of the log: 0 omits the body
// (headers are still logged), -1 logs it in full, a positive value truncates
// the logged body to maxBodySize bytes, and any other negative value behaves
// like 0. At most maxBodySize+1 bytes of the body are read into memory (all of
// it for -1) and the body is restored for the actual exchange. See
// RequestLogger for the memory implications of -1.
func Logger(maxBodySize int, log *slog.Logger) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return Wrap(next, RequestLogger(maxBodySize, log), ResponseLogger(maxBodySize, log))
	}
}

// RequestLogger is a middleware handler that log in structured format a http.Request
// including query parameters, headers, body.
// maxBodySize controls only the body part of the log: 0 omits the body
// (headers are still logged), -1 logs it in full, a positive value truncates
// the logged body to maxBodySize bytes, and any other negative value behaves
// like 0. At most maxBodySize+1 bytes of the body are read into memory (all of
// it for -1) and the body is restored for the actual exchange.
//
// With -1 the entire request body is buffered in memory before the handler
// runs — unbounded for untrusted input and blocking for streaming uploads.
// On internet-facing servers use a positive limit or put BodySizeLimiter in
// front.
func RequestLogger(maxBodySize int, log *slog.Logger) func(http.Handler) http.Handler { //nolint:lll // can't avoid
	return func(next http.Handler) http.Handler {
		fn := func(w http.ResponseWriter, r *http.Request) {
			ctx := r.Context()

			reqInfo, err := httpx.ExtractRequestInfo(r, maxBodySize)
			if err != nil {
				log.LogAttrs(
					ctx, slog.LevelWarn,
					"Failed to get request info",
					slog.String("url", r.URL.String()),
					slog.String("from", r.RemoteAddr),
					slogx.Error(err),
				)

				http.Error(w, http.StatusText(http.StatusInternalServerError), http.StatusInternalServerError)

				return
			}

			ctx = slogx.ContextWithAttrs(ctx, slog.Any("request", reqInfo))
			log.LogAttrs(ctx, slog.LevelDebug, "Received request", slog.Any("request", reqInfo))

			next.ServeHTTP(w, r.WithContext(ctx))
		}

		return http.HandlerFunc(fn)
	}
}

// ResponseLogger is a middleware handler that logs in structured format a http.Response
// including headers, status code, and body.
// maxBodySize controls only the body part of the log: 0 omits the body
// (headers are still logged), -1 logs it in full, a positive value truncates
// the logged body to maxBodySize bytes, and any other negative value behaves
// like 0. At most maxBodySize+1 bytes of the body are read into memory (all of
// it for -1) and the body is restored for the actual exchange.
func ResponseLogger(maxBodySize int, log *slog.Logger) func(http.Handler) http.Handler { //nolint:lll // can't avoid
	return func(next http.Handler) http.Handler {
		fn := func(w http.ResponseWriter, r *http.Request) {
			ctx := r.Context()

			body := &bodyBuffer{limit: maxBodySize}
			{
				buf := bufPool.Get().(*bytes.Buffer) //nolint:errcheck // must be ok
				buf.Reset()

				defer putBuf(buf)

				body.buf = buf
			}

			wrw := httpx.NewWrapResponseWriter(w, r.ProtoMajor)
			wrw.Tee(body)

			start := time.Now()

			// the record is emitted in a defer, so a panicking handler is
			// still logged regardless of where Recoverer sits in the chain
			completed := false
			defer func() {
				// determine log level
				// by default, log level is debug
				// if status code is >=4xx, log level is warn
				// if status code is >=5xx (or the handler panicked), log level is error
				logLevel := slog.LevelDebug
				if !completed || wrw.Status() >= 500 {
					logLevel = slog.LevelError
				} else if wrw.Status() >= 400 {
					logLevel = slog.LevelWarn
				}

				// skip additional processing if log level is not enabled
				if !log.Enabled(ctx, logLevel) {
					return
				}

				// net/http adds some headers on the wire; imitate them on a copy for
				// the log record only — the client-visible headers must not change
				headers := wrw.Header()
				if !httpx.IsUpgradeRequest(r) {
					headers = headers.Clone()

					if headers.Get("Content-Length") == "" {
						headers.Set("Content-Length", strconv.Itoa(body.bytes))
					}

					if headers.Get("Content-Type") == "" && body.buf.Len() > 0 {
						headers.Set("Content-Type", http.DetectContentType(body.buf.Bytes()))
					}
				}

				respInfo, _ := httpx.ExtractResponseInfo(&http.Response{ //nolint:errcheck // should never fail
					StatusCode: wrw.Status(),
					Proto:      r.Proto,
					Header:     headers,
				}, 0)

				if maxBodySize > 0 || maxBodySize == -1 {
					// clone: body.buf returns to the pool when this handler exits
					respInfo.Body = bytes.Clone(body.buf.Bytes())
				}

				attrs := []slog.Attr{
					slog.Duration("duration", time.Since(start)),
					slog.Any("response", respInfo),
				}

				if !completed {
					attrs = append(attrs, slog.Bool("panicked", true))
				}

				log.LogAttrs(ctx, logLevel, "Generated response", attrs...)
			}()

			next.ServeHTTP(wrw, r)

			completed = true
		}

		return http.HandlerFunc(fn)
	}
}
