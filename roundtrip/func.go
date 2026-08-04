package roundtrip

import "net/http"

var _ http.RoundTripper = (*Func)(nil)

// Func is an adapter to allow the use of ordinary functions as http.RoundTripper.
type Func func(*http.Request) (*http.Response, error)

// RoundTrip implements the http.RoundTripper interface by calling the function itself.
func (rt Func) RoundTrip(req *http.Request) (*http.Response, error) {
	return rt(req)
}

// closeRequestBody releases req.Body on paths that return an error without
// handing the request to the next RoundTripper: RoundTrip must close the body
// even on errors, and nothing downstream will.
func closeRequestBody(req *http.Request) {
	if req.Body != nil {
		_ = req.Body.Close() //nolint:errcheck // best-effort release
	}
}
