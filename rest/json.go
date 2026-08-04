package rest

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
)

// JSON is a convenient alias for map[string]any.
type JSON = map[string]any

// RenderJSON sends data as JSON to the provided http.ResponseWriter.
//
// The function sets the Content-Type header to "application/json;
// charset=utf-8" and ensures HTML characters are escaped in the output
// JSON. If encoding the provided data fails, the function sends an internal
// server error using http.Error.
func RenderJSON(w http.ResponseWriter, data any) {
	buf := &bytes.Buffer{}
	enc := json.NewEncoder(buf)
	enc.SetEscapeHTML(true)

	if err := enc.Encode(data); err != nil {
		http.Error(w, http.StatusText(http.StatusInternalServerError), http.StatusInternalServerError)
		return
	}

	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	_, _ = w.Write(buf.Bytes()) //nolint:errcheck,lll // no way to handle error here. No need to handle if we use middleware.WriteErrorLogger
}

// RenderJSONWithStatus sends data as JSON to the provided http.ResponseWriter with a
// custom status code.
//
// This function is similar to RenderJSON, but it allows specifying a custom HTTP
// status code. This is useful when you want to send a JSON response with a status code
// other than 200 (OK).
//
// The function sets the Content-Type header to "application/json; charset=utf-8".
// If encoding the provided data fails, the function sends an internal
// server error using http.Error. For statuses that must not carry a body
// (1xx, 204, 304) only the status is written and data is ignored.
func RenderJSONWithStatus(w http.ResponseWriter, status int, data any) {
	if !bodyAllowedForStatus(status) {
		w.WriteHeader(status)
		return
	}

	buf := &bytes.Buffer{}
	enc := json.NewEncoder(buf)
	enc.SetEscapeHTML(true)

	if err := enc.Encode(data); err != nil {
		http.Error(w, http.StatusText(http.StatusInternalServerError), http.StatusInternalServerError)
		return
	}

	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_, _ = w.Write(buf.Bytes()) //nolint:errcheck,lll // no way to handle error here. No need to handle if we use middleware.WriteErrorLogger
}

// bodyAllowedForStatus mirrors net/http: 1xx, 204 and 304 responses must not
// carry a body.
func bodyAllowedForStatus(status int) bool {
	switch {
	case status >= 100 && status <= 199:
		return false
	case status == http.StatusNoContent:
		return false
	case status == http.StatusNotModified:
		return false
	}

	return true
}

// RenderJSONFromBytes sends binary data as JSON to the provided http.ResponseWriter.
//
// The function sends the provided byte slice as a JSON response without encoding it.
// This can be useful when you have a pre-encoded JSON document that you want to send
// as a response.
//
// The function sets the Content-Type header to "application/json; charset=utf-8".
func RenderJSONFromBytes(w http.ResponseWriter, data []byte) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	_, _ = w.Write(data) //nolint:errcheck,lll // no way to handle error here. No need to handle if we use middleware.WriteErrorLogger
}

// RenderJSONWithHTML sends data as JSON to the provided http.ResponseWriter
// while allowing HTML tags in the output.
//
// This function is similar to RenderJSON, but it doesn't escape HTML characters
// in the output JSON. This behavior can be useful when you want to include HTML
// markup in your JSON responses.
//
// The function sets the Content-Type header to "application/json; charset=utf-8".
// If encoding the provided data fails, the function sends an internal
// server error using http.Error.
func RenderJSONWithHTML(w http.ResponseWriter, v any) {
	encodeJSONWithHTML := func(v any) ([]byte, error) {
		buf := &bytes.Buffer{}
		enc := json.NewEncoder(buf)
		enc.SetEscapeHTML(false)

		if err := enc.Encode(v); err != nil {
			return nil, fmt.Errorf("json encoding failed: %w", err)
		}

		return buf.Bytes(), nil
	}

	data, err := encodeJSONWithHTML(v)
	if err != nil {
		http.Error(w, http.StatusText(http.StatusInternalServerError), http.StatusInternalServerError)
		return
	}

	RenderJSONFromBytes(w, data)
}
