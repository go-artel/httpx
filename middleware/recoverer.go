package middleware

import (
	"errors"
	"log/slog"
	"net/http"
	"runtime/debug"

	"github.com/go-artel/httpx"
)

// Recoverer is a middleware handler that recovers from panics in the application.
// It logs the panic and responds with Internal Server Error unless the response
// header has already been written or the request is a protocol upgrade.
func Recoverer(log *slog.Logger) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		fn := func(w http.ResponseWriter, r *http.Request) {
			ww := httpx.NewWrapResponseWriter(w, r.ProtoMajor)

			defer func() {
				if rvr := recover(); rvr != nil {
					ctx := r.Context()

					if err, ok := rvr.(error); ok && errors.Is(err, http.ErrAbortHandler) {
						log.LogAttrs(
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

					log.LogAttrs(
						ctx, slog.LevelError,
						"Request panic",
						slog.String("protocol", r.Proto),
						slog.String("method", r.Method),
						slog.String("url", r.URL.String()),
						slog.String("from", r.RemoteAddr),
						slog.Any("recover", rvr),
						slog.String("stack", string(debug.Stack())),
					)

					if !ww.Written() && !httpx.IsUpgradeRequest(r) {
						dropEntityHeaders(ww.Header())
						ww.WriteHeader(http.StatusInternalServerError)
					}
				}
			}()
			next.ServeHTTP(ww, r)
		}

		return http.HandlerFunc(fn)
	}
}
