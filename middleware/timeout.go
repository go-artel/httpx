package middleware

import (
	"context"
	"errors"
	"net/http"
	"time"

	"github.com/go-artel/httpx"
)

// Timeout is a middleware that cancels ctx after a given timeout and returns
// a 504 Gateway Timeout to the client, unless the handler has already written
// a response or the request is a protocol upgrade.
//
// It's required that you select the ctx.Done() channel to check for the signal
// if the context has reached its deadline and return, otherwise the timeout
// signal will be just ignored.
func Timeout(timeout time.Duration) func(next http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		fn := func(w http.ResponseWriter, r *http.Request) {
			ctx, cancel := context.WithTimeout(r.Context(), timeout)
			ww := httpx.NewWrapResponseWriter(w, r.ProtoMajor)

			defer func() {
				cancel()

				if errors.Is(ctx.Err(), context.DeadlineExceeded) && !ww.Written() && !httpx.IsUpgradeRequest(r) {
					ww.WriteHeader(http.StatusGatewayTimeout)
				}
			}()

			r = r.WithContext(ctx)
			next.ServeHTTP(ww, r)
		}

		return http.HandlerFunc(fn)
	}
}
