package middleware

import (
	"log/slog"
	"net/http"

	"github.com/go-artel/httpx"
	"github.com/go-artel/slogx"
)

// WriteErrorLogger is a middleware handler that logs if an error occurred while writing the response.
func WriteErrorLogger(log *slog.Logger) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		fn := func(w http.ResponseWriter, r *http.Request) {
			wrw := httpx.NewWrapResponseWriter(w, r.ProtoMajor)
			next.ServeHTTP(wrw, r)

			if err := wrw.Error(); err != nil {
				ctx := r.Context()
				slogx.With(log, ctx).LogAttrs(ctx, slog.LevelError,
					"Failed to write response", slog.Any("error", err))
			}
		}

		return http.HandlerFunc(fn)
	}
}
