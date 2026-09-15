package httpx

import (
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"net/textproto"
)

var _ slog.LogValuer = ResponseInfo{}

// ResponseInfo contains metadata about a http.Response including headers and part of the body.
type ResponseInfo struct {
	Proto      string            `json:"proto"`
	StatusCode int               `json:"status_code"`
	Header     map[string]string `json:"header"`

	// Body is a human-readable capture of the response body, serialized as a
	// JSON string. Invalid UTF-8 (binary bodies) is replaced with U+FFFD
	// during marshalling, so the round-trip is lossy for binary payloads —
	// readability of the logs is chosen over fidelity here.
	Body []byte `json:"body"`
}

// LogValue implements slog.LogValuer.
func (ri ResponseInfo) LogValue() slog.Value {
	return slog.GroupValue(
		slog.Int("status_code", ri.StatusCode),
		slog.String("proto", ri.Proto),
		slog.Any("header", ri.Header),
		bodyAttr(ri.Header["Content-Type"], ri.Body),
	)
}

// MarshalJSON implements json.Marshaler; the body is encoded as a string.
func (ri ResponseInfo) MarshalJSON() ([]byte, error) { //nolint:gocritic // it's MarshalJSON
	type Aux ResponseInfo

	return json.Marshal(struct {
		Aux
		Body string `json:"body"`
	}{
		Aux:  Aux(ri),
		Body: b2s(ri.Body),
	})
}

// UnmarshalJSON implements json.Unmarshaler; the body is decoded from a string.
func (ri *ResponseInfo) UnmarshalJSON(data []byte) error {
	type Aux ResponseInfo

	var aux struct {
		Aux
		Body string `json:"body"`
	}

	if err := json.Unmarshal(data, &aux); err != nil {
		return err
	}

	*ri = ResponseInfo(aux.Aux)
	// copy instead of s2b: the caller may mutate Body, aliasing string memory
	// would be undefined behavior
	ri.Body = []byte(aux.Body)

	return nil
}

// ExtractResponseInfo extracts ResponseInfo from resp. Headers are always
// included; maxBodySize controls only the body: 0 omits it, -1 captures it in
// full, a positive value truncates the captured body to maxBodySize bytes, and
// any other negative value behaves like 0. At most maxBodySize+1 bytes are read
// from resp.Body (all of it for -1) and resp.Body is replaced with a reader that
// still yields the original data.
func ExtractResponseInfo(resp *http.Response, maxBodySize int) (ResponseInfo, error) {
	var res ResponseInfo

	if resp.Body != nil {
		body, bodyDump, err := dumpBody(resp.Body, resp.ContentLength, maxBodySize)
		if err != nil {
			return ResponseInfo{}, fmt.Errorf("failed to dump body: %w", err)
		}

		resp.Body = body
		res.Body = bodyDump
	}

	res.Header = make(map[string]string, len(resp.Header))
	for k, v := range resp.Header {
		var first string
		if len(v) > 0 {
			first = v[0]
		}

		res.Header[textproto.CanonicalMIMEHeaderKey(k)] = first
	}

	res.Proto = resp.Proto
	res.StatusCode = resp.StatusCode

	return res, nil
}
