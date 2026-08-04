package rest

import "net/http"

// RenderHTML writes the given HTML content to the response with Content-Type "text/html; charset=utf-8".
// The status code is set to 200 OK.
func RenderHTML(w http.ResponseWriter, html []byte) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	_, _ = w.Write(html) //nolint:errcheck,lll // no way to handle error here. No need to handle if we use middleware.WriteErrorLogger
}

// RenderHTMLWithStatus writes the given HTML content to the response with Content-Type "text/html; charset=utf-8".
// The status code is set to the provided value. For statuses that must not
// carry a body (1xx, 204, 304) only the status is written and html is ignored.
func RenderHTMLWithStatus(w http.ResponseWriter, status int, html []byte) {
	if !bodyAllowedForStatus(status) {
		w.WriteHeader(status)
		return
	}

	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(status)

	_, _ = w.Write(html) //nolint:errcheck,lll // no way to handle error here. No need to handle if we use middleware.WriteErrorLogger
}
