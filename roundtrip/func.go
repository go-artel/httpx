package roundtrip

import "net/http"

var _ http.RoundTripper = (*Func)(nil)

// Func is an adapter to allow the use of ordinary functions as http.RoundTripper.
type Func func(*http.Request) (*http.Response, error)

// RoundTrip implements the http.RoundTripper interface by calling the function itself.
func (rt Func) RoundTrip(req *http.Request) (*http.Response, error) {
	return rt(req)
}
