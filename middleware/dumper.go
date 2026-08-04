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

// Dumper is a middleware handler that dump the request and response to logger.
// maxBodySize controls only the body part of the dump: 0 omits the body
// (headers are still dumped), -1 dumps it in full, a positive value truncates
// the dumped body to maxBodySize bytes, and any other negative value behaves
// like 0. At most maxBodySize+1 bytes of the body are read into memory (all of
// it for -1) and the body is restored for the actual exchange. See
// RequestDumper for the memory implications of -1.
func Dumper(maxBodySize int, log *slog.Logger) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return Wrap(next, RequestDumper(maxBodySize, log), ResponseDumper(maxBodySize, log))
	}
}

// RequestDumper is a middleware handler that logs dump of the entire HTTP request, including the body, if specified.
// maxBodySize controls only the body part of the dump: 0 omits the body
// (headers are still dumped), -1 dumps it in full, a positive value truncates
// the dumped body to maxBodySize bytes, and any other negative value behaves
// like 0. At most maxBodySize+1 bytes of the body are read into memory (all of
// it for -1) and the body is restored for the actual exchange.
//
// With -1 the entire request body is buffered in memory before the handler
// runs — unbounded for untrusted input and blocking for streaming uploads.
// On internet-facing servers use a positive limit or put BodySizeLimiter in
// front.
func RequestDumper(maxBodySize int, log *slog.Logger) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		fn := func(w http.ResponseWriter, r *http.Request) {
			ctx := r.Context()

			dump, err := httpx.DumpRequest(r, maxBodySize)
			if err != nil {
				log.LogAttrs(
					ctx, slog.LevelWarn,
					"Failed to dump request",
					slog.String("url", r.URL.String()),
					slog.String("from", r.RemoteAddr),
					slog.String("request", string(dump)),
					slogx.Error(err),
				)
				http.Error(w, http.StatusText(http.StatusInternalServerError), http.StatusInternalServerError)

				return
			}

			ctx = slogx.ContextWithAttrs(ctx, slog.String("request_dump", string(dump)))
			log.LogAttrs(ctx, slog.LevelDebug, "Received request", slog.String("request_dump", string(dump)))

			next.ServeHTTP(w, r.WithContext(ctx))
		}

		return http.HandlerFunc(fn)
	}
}

// ResponseDumper is a middleware handler that logs dump of the entire HTTP response, including the body, if specified.
// maxBodySize controls only the body part of the dump: 0 omits the body
// (headers are still dumped), -1 dumps it in full, a positive value truncates
// the dumped body to maxBodySize bytes, and any other negative value behaves
// like 0. At most maxBodySize+1 bytes of the body are read into memory (all of
// it for -1) and the body is restored for the actual exchange.
func ResponseDumper(maxBodySize int, log *slog.Logger) func(http.Handler) http.Handler { //nolint:lll // can't avoid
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
				// the dump only — the client-visible headers must not change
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

				fakeResp := &http.Response{
					StatusCode:    wrw.Status(),
					Proto:         r.Proto,
					ProtoMajor:    r.ProtoMajor,
					ProtoMinor:    r.ProtoMinor,
					Header:        headers,
					ContentLength: int64(body.bytes),
					// don't put body here for reducing allocations
				}

				dump, _ := httpx.DumpResponse(fakeResp, 0) //nolint:errcheck // should never fail
				dump = append(dump, body.buf.Bytes()...)

				attrs := []slog.Attr{
					slog.Int("status_code", wrw.Status()),
					slog.Duration("duration", time.Since(start)),
					slog.String("response_dump", string(dump)),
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
