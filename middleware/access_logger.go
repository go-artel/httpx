package middleware

import (
	"log/slog"
	"net/http"
	"net/url"
	"time"

	"github.com/go-artel/httpx"
	"github.com/go-artel/slogx"
)

// AccessLogger is a middleware handler that implements access logging in structured format.
func AccessLogger(log *slog.Logger) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		fn := func(w http.ResponseWriter, r *http.Request) {
			ww := httpx.NewWrapResponseWriter(w, r.ProtoMajor)
			start := time.Now()

			next.ServeHTTP(ww, r)

			reqURL := r.URL.String()
			if unescURL, err := url.QueryUnescape(reqURL); err == nil {
				reqURL = unescURL
			}

			ctx := r.Context()
			slogx.With(log, ctx).LogAttrs(
				ctx, slog.LevelInfo,
				"Request processed",
				slog.String("remote_addr", r.RemoteAddr),
				slog.String("protocol", r.Proto),
				slog.String("method", r.Method),
				slog.String("url", reqURL),
				slog.Int("status_code", ww.Status()),
				slog.Duration("duration", time.Since(start)),
				slog.String("user_agent", r.Header.Get("User-Agent")),
			)
		}

		return http.HandlerFunc(fn)
	}
}
