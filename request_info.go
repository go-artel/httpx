package httpx

import (
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"net/textproto"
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

	// Body is a human-readable capture of the request body, serialized as a
	// JSON string. Invalid UTF-8 (binary bodies) is replaced with U+FFFD
	// during marshalling, so the round-trip is lossy for binary payloads —
	// readability of the logs is chosen over fidelity here.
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
	// copy instead of s2b: the caller may mutate Body, aliasing string memory
	// would be undefined behavior
	ri.Body = []byte(aux.Body)

	return nil
}

// ExtractRequestInfo extracts RequestInfo from req. Headers are always
// included; maxBodySize controls only the body: 0 omits it, -1 captures it in
// full, a positive value truncates the captured body to maxBodySize bytes, and
// any other negative value behaves like 0. The body is taken from req.GetBody
// when available, leaving req.Body untouched; otherwise at most maxBodySize+1
// bytes are read from req.Body (all of it for -1) and req.Body is replaced with
// a reader that still yields the original data.
func ExtractRequestInfo(req *http.Request, maxBodySize int) (RequestInfo, error) {
	var res RequestInfo

	bodyDump, err := requestBodyDump(req, maxBodySize)
	if err != nil {
		return RequestInfo{}, err
	}

	res.Body = bodyDump

	res.Header = make(map[string]string, len(req.Header))
	for k, v := range req.Header {
		var first string
		if len(v) > 0 {
			first = v[0]
		}

		res.Header[textproto.CanonicalMIMEHeaderKey(k)] = first
	}

	if req.URL != nil {
		res.URL = req.URL.String()
		res.Path = req.URL.Path

		query := req.URL.Query()
		res.Query = make(map[string]string, len(query))

		for k, v := range query {
			var first string
			if len(v) > 0 {
				first = v[0]
			}

			res.Query[k] = first
		}
	}

	res.RemoteAddr = req.RemoteAddr
	res.Host = req.Host
	res.Proto = req.Proto
	res.Method = req.Method

	return res, nil
}

// requestBodyDump dumps the request body from req.GetBody when available —
// leaving req.Body untouched — and from req.Body otherwise, replacing it with a
// reader that still yields the original data.
func requestBodyDump(req *http.Request, maxBodySize int) ([]byte, error) {
	if maxBodySize == 0 || maxBodySize < -1 {
		return nil, nil
	}

	if req.GetBody == nil {
		if req.Body == nil {
			return nil, nil
		}

		restored, dump, err := dumpBody(req.Body, req.ContentLength, maxBodySize)
		if err != nil {
			return nil, fmt.Errorf("failed to dump body: %w", err)
		}

		req.Body = restored

		return dump, nil
	}

	bodyCopy, err := req.GetBody()
	if err != nil {
		return nil, fmt.Errorf("failed to get request body: %w", err)
	}

	if bodyCopy == nil {
		return nil, nil
	}

	restored, dump, err := dumpBody(bodyCopy, req.ContentLength, maxBodySize)
	if err != nil {
		return nil, fmt.Errorf("failed to dump body: %w", err)
	}

	if err := restored.Close(); err != nil {
		return nil, fmt.Errorf("closing body copy: %w", err)
	}

	return dump, nil
}

// bodyAttr renders a dumped body as a slog attribute: raw JSON when the content type is
// application/json and the bytes are valid JSON, otherwise a plain string.
func bodyAttr(contentType string, body []byte) slog.Attr {
	if strings.Contains(contentType, "application/json") && json.Valid(body) {
		return slog.Any("body", json.RawMessage(body))
	}

	return slog.String("body", string(body))
}
