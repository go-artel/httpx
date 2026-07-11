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
// maxBodySize is the maximum size of the body to dump. If maxBodySize is 0, no dump is performed.
// If maxBodySize is -1, the entire body is dumped. If maxBodySize is greater than 0, the body is truncated
// to maxBodySize bytes before being dumped.
func Logger(maxBodySize int, log *slog.Logger) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return Wrap(next, RequestLogger(maxBodySize, log), ResponseLogger(maxBodySize, log))
	}
}

// RequestLogger is a middleware handler that log in structured format a http.Request
// including query parameters, headers, body.
// maxBodySize is the maximum size of the body to dump. If maxBodySize is 0, no dump is performed.
// If maxBodySize is -1, the entire body is dumped. If maxBodySize is greater than 0, the body is truncated
// to maxBodySize bytes before being dumped.
func RequestLogger(maxBodySize int, log *slog.Logger) func(http.Handler) http.Handler { //nolint:lll // can't avoid
	return func(next http.Handler) http.Handler {
		fn := func(w http.ResponseWriter, r *http.Request) {
			ctx := r.Context()

			reqInfo, err := httpx.ExtractRequestInfo(r, maxBodySize)
			if err != nil {
				slogx.With(log, ctx).LogAttrs(
					ctx, slog.LevelWarn,
					"Failed to get request info",
					slog.String("url", r.URL.String()),
					slog.String("from", r.RemoteAddr),
					slog.Any("error", err),
				)

				http.Error(w, http.StatusText(http.StatusInternalServerError), http.StatusInternalServerError)

				return
			}

			ctx = slogx.ContextWithAttrs(ctx, slog.Any("request", reqInfo))
			slogx.With(log, ctx).LogAttrs(ctx, slog.LevelDebug, "Received request")

			next.ServeHTTP(w, r.WithContext(ctx))
		}

		return http.HandlerFunc(fn)
	}
}

// ResponseLogger is a middleware handler that logs in structured format a http.Response
// including headers, status code, and body.
// maxBodySize is the maximum size of the body to dump. If maxBodySize is 0, no dump is performed.
// If maxBodySize is -1, the entire body is dumped. If maxBodySize is greater than 0, the body is truncated
// to maxBodySize bytes before being dumped.
func ResponseLogger(maxBodySize int, log *slog.Logger) func(http.Handler) http.Handler { //nolint:lll // can't avoid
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

			// fake http.Response for dumping and don't put body.buf.Bytes() here for reducing allocations
			respInfo, _ := httpx.ExtractResponseInfo(&http.Response{ //nolint:errcheck // should never fail
				StatusCode: wrw.Status(),
				Proto:      r.Proto,
				Header:     wrw.Header(),
			}, 0)

			if maxBodySize > 0 || maxBodySize == -1 {
				respInfo.Body = body.buf.Bytes()
			}

			l.LogAttrs(
				ctx, logLevel, "Generated response",
				slog.Float64("execution_time", time.Since(start).Seconds()),
				slog.Any("response", respInfo),
			)
		}

		return http.HandlerFunc(fn)
	}
}
