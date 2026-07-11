package middleware

import (
	"bytes"
	"io"
	"log/slog"
	"net/http"

	"github.com/go-artel/slogx"
)

// BodySizeLimiter middleware checks if body size is above the limit and returns StatusRequestEntityTooLarge (413).
func BodySizeLimiter(limit int64, log *slog.Logger) func(http.Handler) http.Handler {
	return func(h http.Handler) http.Handler {
		fn := func(w http.ResponseWriter, r *http.Request) {
			ctx := r.Context()

			// check ContentLength
			if r.ContentLength > limit {
				w.WriteHeader(http.StatusRequestEntityTooLarge)
				return
			}

			// check limit of the actual body
			content, err := io.ReadAll(io.LimitReader(r.Body, limit+1))
			if err != nil {
				slogx.With(log, ctx).LogAttrs(ctx, slog.LevelWarn,
					"Failed to read request body", slog.Any("error", err))
				w.WriteHeader(http.StatusServiceUnavailable)

				return
			}

			if err := r.Body.Close(); err != nil { // the original body already consumed
				slogx.With(log, ctx).LogAttrs(ctx, slog.LevelWarn,
					"Failed to close request body", slog.Any("error", err))
			}

			if int64(len(content)) > limit {
				w.WriteHeader(http.StatusRequestEntityTooLarge)

				return
			}

			r.Body = io.NopCloser(bytes.NewReader(content))
			h.ServeHTTP(w, r)
		}

		return http.HandlerFunc(fn)
	}
}
