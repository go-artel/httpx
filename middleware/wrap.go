package middleware

import (
	"net/http"
	"slices"
)

// Wrap is a function that takes a list of middleware and an HTTP handler and wraps the handler with the middleware.
// It applies the middleware in reverse order, i.e., the last middleware in the list will be applied first.
func Wrap(handler http.Handler, mws ...func(http.Handler) http.Handler) http.Handler {
	if len(mws) == 0 {
		return handler
	}

	res := handler
	for _, mw := range slices.Backward(mws) {
		res = mw(res)
	}

	return res
}
