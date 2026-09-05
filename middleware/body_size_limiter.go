package middleware

import (
	"bytes"
	"io"
	"log/slog"
	"math"
	"net/http"

	"github.com/go-artel/slogx"
)

// BodySizeLimiter middleware rejects requests whose body exceeds limit bytes
// with StatusRequestEntityTooLarge (413). The body is buffered in memory (up to
// limit+1 bytes) to verify its actual size; body read failures are reported as
// StatusServiceUnavailable (503). A negative limit disables the check.
func BodySizeLimiter(limit int64, log *slog.Logger) func(http.Handler) http.Handler {
	return func(h http.Handler) http.Handler {
		if limit < 0 {
			return h
		}

		fn := func(w http.ResponseWriter, r *http.Request) {
			ctx := r.Context()

			// check ContentLength
			if r.ContentLength > limit {
				w.WriteHeader(http.StatusRequestEntityTooLarge)
				return
			}

			// hand-built requests may carry no body at all
			if r.Body == nil {
				h.ServeHTTP(w, r)
				return
			}

			readLimit := limit + 1
			if readLimit < 0 { // limit+1 overflowed
				readLimit = math.MaxInt64
			}

			// check limit of the actual body
			content, err := io.ReadAll(io.LimitReader(r.Body, readLimit))
			if err != nil {
				log.LogAttrs(ctx, slog.LevelWarn,
					"Failed to read request body", slogx.Error(err))
				w.WriteHeader(http.StatusServiceUnavailable)

				return
			}

			if err := r.Body.Close(); err != nil { // the original body already consumed
				log.LogAttrs(ctx, slog.LevelWarn,
					"Failed to close request body", slogx.Error(err))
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
