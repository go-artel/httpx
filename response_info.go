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

	// bytes will be converted to string in MarshalJSON and back in UnmarshalJSON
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
	ri.Body = s2b(aux.Body)

	return nil
}

// ExtractResponseInfo extracts ResponseInfo from a http.Response including headers and part of the body.
// maxBodySize is the maximum size of the body to dump. If maxBodySize is 0, no dump is performed.
// If maxBodySize is -1, the entire body is dumped. If maxBodySize is greater than 0, the body is truncated
// to maxBodySize bytes before being dumped.
func ExtractResponseInfo(resp *http.Response, maxBodySize int) (ResponseInfo, error) {
	var res ResponseInfo

	if resp.Body != nil {
		body, bodyDump, err := dumpBody(resp.Body, maxBodySize)
		if err != nil {
			return ResponseInfo{}, fmt.Errorf("failed to dump body: %w", err)
		}

		resp.Body = body
		res.Body = bodyDump
	}

	res.Header = make(map[string]string, len(resp.Header))

	if resp.Header != nil {
		for k := range resp.Header {
			res.Header[textproto.CanonicalMIMEHeaderKey(k)] = resp.Header.Get(k)
		}
	}

	res.Proto = resp.Proto
	res.StatusCode = resp.StatusCode

	return res, nil
}
