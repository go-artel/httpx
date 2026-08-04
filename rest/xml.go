package rest

import (
	"bytes"
	"encoding/xml"
	"net/http"
)

// RenderXML sends data as XML to the provided http.ResponseWriter.
//
// The function sets the Content-Type header to "application/xml;
// charset=utf-8". If encoding the provided data fails, the function sends an internal
// server error using http.Error.
func RenderXML(w http.ResponseWriter, data any) {
	buf := &bytes.Buffer{}
	_, _ = buf.WriteString(xml.Header)

	if err := xml.NewEncoder(buf).Encode(data); err != nil {
		http.Error(w, http.StatusText(http.StatusInternalServerError), http.StatusInternalServerError)
		return
	}

	w.Header().Set("Content-Type", "application/xml; charset=utf-8")
	_, _ = w.Write(buf.Bytes()) //nolint:errcheck,lll // no way to handle error here. No need to handle if we use middleware.WriteErrorLogger
}

// RenderXMLWithStatus sends data as XML to the provided http.ResponseWriter with a
// status code.
//
// This function is similar to RenderXML, but it allows specifying a custom HTTP
// status code. This is useful when you want to send a XML response with a status code
// other than 200 (OK).
//
// The function sets the Content-Type header to "application/xml; charset=utf-8".
// If encoding the provided data fails, the function sends an internal
// server error using http.Error. For statuses that must not carry a body
// (1xx, 204, 304) only the status is written and data is ignored.
func RenderXMLWithStatus(w http.ResponseWriter, status int, data any) {
	if !bodyAllowedForStatus(status) {
		w.WriteHeader(status)
		return
	}

	buf := &bytes.Buffer{}
	_, _ = buf.WriteString(xml.Header)

	enc := xml.NewEncoder(buf)
	if err := enc.Encode(data); err != nil {
		http.Error(w, http.StatusText(http.StatusInternalServerError), http.StatusInternalServerError)
		return
	}

	w.Header().Set("Content-Type", "application/xml; charset=utf-8")
	w.WriteHeader(status)
	_, _ = w.Write(buf.Bytes()) //nolint:errcheck,lll // no way to handle error here. No need to handle if we use middleware.WriteErrorLogger
}

// RenderXMLFromBytes sends binary data as XML to the provided http.ResponseWriter.
//
// The function sets the Content-Type header to "application/xml; charset=utf-8".
func RenderXMLFromBytes(w http.ResponseWriter, data []byte) {
	w.Header().Set("Content-Type", "application/xml; charset=utf-8")
	_, _ = w.Write(data) //nolint:errcheck,lll // no way to handle error here. No need to handle if we use middleware.WriteErrorLogger
}
