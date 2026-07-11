package roundtrip

import (
	"net/http"
	"slices"
)

// Wrap function wraps an existing http.RoundTripper with a sequence of middlewares
func Wrap(rt http.RoundTripper, mws ...func(http.RoundTripper) http.RoundTripper) http.RoundTripper {
	if len(mws) == 0 {
		return rt
	}

	res := rt
	for _, mw := range slices.Backward(mws) {
		res = mw(res)
	}

	return res
}
