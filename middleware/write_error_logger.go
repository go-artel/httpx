package middleware

import (
	"log/slog"
	"net/http"

	"github.com/go-artel/httpx"
	"github.com/go-artel/slogx"
)

// WriteErrorLogger is a middleware handler that logs if an error occurred while writing the response.
// The check runs in a defer, so a write error is reported even when the
// handler panics afterwards.
func WriteErrorLogger(log *slog.Logger) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		fn := func(w http.ResponseWriter, r *http.Request) {
			wrw := httpx.NewWrapResponseWriter(w, r.ProtoMajor)

			defer func() {
				if err := wrw.Error(); err != nil {
					log.LogAttrs(r.Context(), slog.LevelError,
						"Failed to write response", slogx.Error(err))
				}
			}()

			next.ServeHTTP(wrw, r)
		}

		return http.HandlerFunc(fn)
	}
}
