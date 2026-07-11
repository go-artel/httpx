package httpx

import (
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/textproto"
	"net/url"
	"strings"
)

var _ slog.LogValuer = RequestInfo{}

// RequestInfo contains metadata about a http.Request including query parameters, headers, and part of the body.
type RequestInfo struct {
	RemoteAddr string            `json:"remote_addr"`
	Host       string            `json:"host"`
	Proto      string            `json:"proto"`
	Method     string            `json:"method"`
	URL        string            `json:"url"`
	Path       string            `json:"path"`
	Query      map[string]string `json:"query"`
	Header     map[string]string `json:"header"`

	// bytes will be converted to string in MarshalJSON and back in UnmarshalJSON
	Body []byte `json:"body"`
}

// LogValue implements slog.LogValuer.
func (ri RequestInfo) LogValue() slog.Value {
	return slog.GroupValue(
		slog.String("remote_addr", ri.RemoteAddr),
		slog.String("host", ri.Host),
		slog.String("proto", ri.Proto),
		slog.String("method", ri.Method),
		slog.String("url", ri.URL),
		slog.String("path", ri.Path),
		slog.Any("query", ri.Query),
		slog.Any("header", ri.Header),
		bodyAttr(ri.Header["Content-Type"], ri.Body),
	)
}

// MarshalJSON implements json.Marshaler; the body is encoded as a string.
func (ri RequestInfo) MarshalJSON() ([]byte, error) { //nolint:gocritic // it's MarshalJSON
	type Aux RequestInfo

	return json.Marshal(struct {
		Aux
		Body string `json:"body"`
	}{
		Aux:  Aux(ri),
		Body: b2s(ri.Body),
	})
}

// UnmarshalJSON implements json.Unmarshaler; the body is decoded from a string.
func (ri *RequestInfo) UnmarshalJSON(data []byte) error {
	type Aux RequestInfo

	var aux struct {
		Aux
		Body string `json:"body"`
	}

	if err := json.Unmarshal(data, &aux); err != nil {
		return err
	}

	*ri = RequestInfo(aux.Aux)
	ri.Body = s2b(aux.Body)

	return nil
}

// ExtractRequestInfo extracts RequestInfo from a http.Request.
// maxBodySize is the maximum size of the body to dump. If maxBodySize is 0, no dump is performed.
// If maxBodySize is -1, the entire body is dumped. If maxBodySize is greater than 0, the body is truncated
// to maxBodySize bytes before being dumped.
func ExtractRequestInfo(req *http.Request, maxBodySize int) (RequestInfo, error) {
	var res RequestInfo

	getRequestBody := func(req *http.Request) (io.ReadCloser, error) {
		if req.GetBody != nil {
			return req.GetBody()
		}

		return req.Body, nil
	}

	requestBody, err := getRequestBody(req)
	if err != nil {
		return RequestInfo{}, fmt.Errorf("failed to get request body: %w", err)
	}

	if requestBody != nil {
		body, bodyDump, dumpErr := dumpBody(requestBody, maxBodySize)
		if dumpErr != nil {
			return RequestInfo{}, fmt.Errorf("failed to dump body: %w", dumpErr)
		}

		req.Body = body
		res.Body = bodyDump
	}

	res.Header = make(map[string]string, len(req.Header))

	if req.Header != nil {
		for k := range req.Header {
			res.Header[textproto.CanonicalMIMEHeaderKey(k)] = req.Header.Get(k)
		}
	}

	if req.URL != nil {
		res.URL = req.URL.String()
		res.Query = make(map[string]string, len(req.URL.Query()))
		res.Path = req.URL.Path

		for k := range req.URL.Query() {
			res.Query[k] = req.URL.Query().Get(k)
		}
	}

	res.RemoteAddr = req.RemoteAddr
	res.Host = req.Host
	res.Proto = req.Proto
	res.Method = req.Method

	if unescURL, err := url.QueryUnescape(res.URL); err == nil {
		res.URL = unescURL
	}

	if unescURL, err := url.QueryUnescape(res.Path); err == nil {
		res.Path = unescURL
	}

	return res, nil
}

// bodyAttr renders a dumped body as a slog attribute: raw JSON when the content type is
// application/json and the bytes are valid JSON, otherwise a plain string.
func bodyAttr(contentType string, body []byte) slog.Attr {
	if strings.Contains(contentType, "application/json") && json.Valid(body) {
		return slog.Any("body", json.RawMessage(body))
	}

	return slog.String("body", string(body))
}
