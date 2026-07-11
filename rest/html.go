package rest

import "net/http"

// RenderHTML writes the given HTML content to the response with Content-Type "text/html; charset=utf-8".
// The status code is set to 200 OK.
func RenderHTML(w http.ResponseWriter, html []byte) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	_, _ = w.Write(html) //nolint:errcheck,lll // no way to handle error here. No need to handle if we use middleware.WriteErrorLogger
}

// RenderHTMLWithStatus writes the given HTML content to the response with Content-Type "text/html; charset=utf-8".
// The status code is set to the provided value.
func RenderHTMLWithStatus(w http.ResponseWriter, status int, html []byte) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(status)

	_, _ = w.Write(html) //nolint:errcheck,lll // no way to handle error here. No need to handle if we use middleware.WriteErrorLogger
}
