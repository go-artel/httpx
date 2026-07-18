package roundtrip

import (
	"net/http"
)

// Hook is a structure that provides hooks that are invoked before and after a round trip.
type Hook struct {
	Before func(*http.Request)
	After  func(*http.Response, error)
}

// RoundTrip returns a middleware around next whose roundtripper invokes the
// Before hook before each request and the After hook after it. Note that Hook
// itself is not an http.RoundTripper — RoundTrip builds one.
func (h *Hook) RoundTrip(next http.RoundTripper) http.RoundTripper {
	fn := func(req *http.Request) (*http.Response, error) {
		if h.Before != nil {
			h.Before(req)
		}

		res, err := next.RoundTrip(req)

		if h.After != nil {
			h.After(res, err)
		}

		return res, err
	}

	return Func(fn)
}

// HookMerger merges a list of Hook into a single middleware.
func HookMerger(hooks ...Hook) func(next http.RoundTripper) http.RoundTripper {
	return func(next http.RoundTripper) http.RoundTripper {
		fn := func(req *http.Request) (*http.Response, error) {
			for _, hook := range hooks {
				if hook.Before != nil {
					hook.Before(req)
				}
			}

			resp, err := next.RoundTrip(req)

			for _, hook := range hooks {
				if hook.After != nil {
					hook.After(resp, err)
				}
			}

			return resp, err
		}

		return Func(fn)
	}
}
