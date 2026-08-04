package middleware

import (
	"log/slog"
	"net/http"
	"time"

	"github.com/go-artel/httpx"
)

// AccessLogger is a middleware handler that implements access logging in structured format.
// The line is emitted in a defer, so a panicking handler is still logged
// (at error level, with panicked=true) regardless of where Recoverer sits in
// the chain.
func AccessLogger(log *slog.Logger) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		fn := func(w http.ResponseWriter, r *http.Request) {
			ww := httpx.NewWrapResponseWriter(w, r.ProtoMajor)
			start := time.Now()

			completed := false
			defer func() {
				// the raw request URI is logged verbatim: unescaping would corrupt
				// '+', %26 and %2F sequences and make distinct URLs ambiguous
				reqURL := r.RequestURI
				if reqURL == "" {
					reqURL = r.URL.String()
				}

				level := slog.LevelInfo
				attrs := []slog.Attr{
					slog.String("remote_addr", r.RemoteAddr),
					slog.String("protocol", r.Proto),
					slog.String("method", r.Method),
					slog.String("url", reqURL),
					slog.Int("status_code", ww.Status()),
					slog.Duration("duration", time.Since(start)),
					slog.String("user_agent", r.Header.Get("User-Agent")),
				}

				if !completed {
					level = slog.LevelError

					attrs = append(attrs, slog.Bool("panicked", true))
				}

				log.LogAttrs(r.Context(), level, "Request processed", attrs...)
			}()

			next.ServeHTTP(ww, r)

			completed = true
		}

		return http.HandlerFunc(fn)
	}
}
