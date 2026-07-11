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
// maxBodySize is the maximum size of the body to dump. If maxBodySize is 0, no dump is performed.
// If maxBodySize is -1, the entire body is dumped. If maxBodySize is greater than 0, the body is truncated
// to maxBodySize bytes before being dumped.
func Dumper(maxBodySize int, log *slog.Logger) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return Wrap(next, RequestDumper(maxBodySize, log), ResponseDumper(maxBodySize, log))
	}
}

// RequestDumper is a middleware handler that logs dump of the entire HTTP request, including the body, if specified.
// maxBodySize is the maximum size of the body to dump. If maxBodySize is 0, no dump is performed.
// If maxBodySize is -1, the entire body is dumped. If maxBodySize is greater than 0, the body is truncated
// to maxBodySize bytes before being dumped.
func RequestDumper(maxBodySize int, log *slog.Logger) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		fn := func(w http.ResponseWriter, r *http.Request) {
			ctx := r.Context()

			dump, err := httpx.DumpRequest(r, maxBodySize)
			if err != nil {
				slogx.With(log, ctx).LogAttrs(
					ctx, slog.LevelWarn,
					"Failed to dump request",
					slog.String("url", r.URL.String()),
					slog.String("from", r.RemoteAddr),
					slog.String("request", string(dump)),
					slog.Any("error", err),
				)
				http.Error(w, http.StatusText(http.StatusInternalServerError), http.StatusInternalServerError)

				return
			}

			ctx = slogx.ContextWithAttrs(ctx, slog.String("request_dump", string(dump)))
			slogx.With(log, ctx).LogAttrs(ctx, slog.LevelDebug, "Received request")

			next.ServeHTTP(w, r.WithContext(ctx))
		}

		return http.HandlerFunc(fn)
	}
}

// ResponseDumper is a middleware handler that logs dump of the entire HTTP response, including the body, if specified.
// maxBodySize is the maximum size of the body to dump. If maxBodySize is 0, no dump is performed.
// If maxBodySize is -1, the entire body is dumped. If maxBodySize is greater than 0, the body is truncated
// to maxBodySize bytes before being dumped.
func ResponseDumper(maxBodySize int, log *slog.Logger) func(http.Handler) http.Handler { //nolint:lll // can't avoid
	return func(next http.Handler) http.Handler {
		fn := func(w http.ResponseWriter, r *http.Request) {
			ctx := r.Context()
			l := slogx.With(log, ctx)

			body := &bodyBuffer{limit: maxBodySize}
			{
				buf := bufPool.Get().(*bytes.Buffer) //nolint:errcheck // must be ok
				buf.Reset()

				defer bufPool.Put(buf)

				body.buf = buf
			}

			wrw := httpx.NewWrapResponseWriter(w, r.ProtoMajor)
			wrw.Tee(body)

			start := time.Now()

			next.ServeHTTP(wrw, r)

			// some headers may be added automatically by GO so imitate some of them
			if !httpx.IsUpgradeRequest(r) {
				if wrw.Header().Get("Content-Length") == "" {
					wrw.Header().Set("Content-Length", strconv.Itoa(body.bytes))
				}

				if wrw.Header().Get("Content-Type") == "" && body.buf.Len() > 0 {
					wrw.Header().Set("Content-Type", http.DetectContentType(body.buf.Bytes()))
				}
			}

			// determine log level
			// by default, log level is debug
			// if status code is >=4xx, log level is warn
			// if status code is >=5xx, log level is error
			logLevel := slog.LevelDebug
			if wrw.Status() >= 500 {
				logLevel = slog.LevelError
			} else if wrw.Status() >= 400 {
				logLevel = slog.LevelWarn
			}

			// skip additional processing if log level is not enabled
			if !l.Enabled(ctx, logLevel) {
				return
			}

			fakeResp := &http.Response{
				StatusCode:    wrw.Status(),
				Proto:         r.Proto,
				ProtoMajor:    r.ProtoMajor,
				ProtoMinor:    r.ProtoMinor,
				Header:        wrw.Header(),
				ContentLength: int64(body.bytes),
				// don't put body here for reducing allocations
			}

			dump, _ := httpx.DumpResponse(fakeResp, 0) //nolint:errcheck // should never fail
			dump = append(dump, body.buf.Bytes()...)

			l.LogAttrs(
				ctx, logLevel, "Generated response",
				slog.Int("status_code", wrw.Status()),
				slog.Float64("execution_time", time.Since(start).Seconds()),
				slog.String("response_dump", string(dump)),
			)
		}

		return http.HandlerFunc(fn)
	}
}
