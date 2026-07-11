package middleware

import (
	"errors"
	"log/slog"
	"net/http"
	"runtime/debug"

	"github.com/go-artel/slogx"
)

// Recoverer is a middleware handler that recovers from panics in the application.
// It logs the panic and writes Internal Server Error header if possible.
func Recoverer(log *slog.Logger) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		fn := func(w http.ResponseWriter, r *http.Request) {
			defer func() {
				if rvr := recover(); rvr != nil {
					ctx := r.Context()

					if err, ok := rvr.(error); ok && errors.Is(err, http.ErrAbortHandler) {
						slogx.With(log, ctx).LogAttrs(
							ctx, slog.LevelError,
							"Request aborted",
							slog.String("protocol", r.Proto),
							slog.String("method", r.Method),
							slog.String("url", r.URL.String()),
							slog.String("from", r.RemoteAddr),
						)

						// we don't recover http.ErrAbortHandler so the response to the client is aborted
						panic(rvr)
					}

					slogx.With(log, ctx).LogAttrs(
						ctx, slog.LevelError,
						"Request panic",
						slog.String("protocol", r.Proto),
						slog.String("method", r.Method),
						slog.String("url", r.URL.String()),
						slog.String("from", r.RemoteAddr),
						slog.Any("recover", rvr),
						slog.String("stack", string(debug.Stack())),
					)
					w.WriteHeader(http.StatusInternalServerError)
				}
			}()
			next.ServeHTTP(w, r)
		}

		return http.HandlerFunc(fn)
	}
}
