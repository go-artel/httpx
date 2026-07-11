package httpx

import (
	"bytes"
	"fmt"
	"io"
	"net/http"
	"net/http/httputil"
	"unsafe"
)

// DumpRequest the entire HTTP request, including the body, if specified.
// maxBodySize is the maximum size of the body to dump. If maxBodySize is 0, no dump is performed.
// If maxBodySize is -1, the entire body is dumped. If maxBodySize is greater than 0, the body is truncated
// to maxBodySize bytes before being dumped.
func DumpRequest(req *http.Request, maxBodySize int) ([]byte, error) {
	dump, err := httputil.DumpRequest(req, maxBodySize == -1)
	if err != nil {
		return nil, fmt.Errorf("dumping request: %w", err)
	}

	if maxBodySize > 0 && req.Body != nil {
		body, bodyDump, err := dumpBody(req.Body, maxBodySize)
		if err != nil {
			return nil, fmt.Errorf("failed to dump body: %w", err)
		}

		dump = append(dump, bodyDump...)

		// restore the original body
		req.Body = body
	}

	return dump, nil
}

// DumpResponse the entire HTTP response, including the body, if specified.
// maxBodySize is the maximum size of the body to dump. If maxBodySize is 0, no dump is performed.
// If maxBodySize is -1, the entire body is dumped. If maxBodySize is greater than 0, the body is truncated
// to maxBodySize bytes before being dumped.
func DumpResponse(resp *http.Response, maxBodySize int) ([]byte, error) {
	dump, err := httputil.DumpResponse(resp, maxBodySize == -1)
	if err != nil {
		return nil, fmt.Errorf("dumping response: %w", err)
	}

	if maxBodySize <= 0 || resp.Body == nil {
		return dump, nil
	}

	body, bodyDump, err := dumpBody(resp.Body, maxBodySize)
	if err != nil {
		return nil, fmt.Errorf("failed to dump body: %w", err)
	}

	dump = append(dump, bodyDump...)

	// restore the original body
	resp.Body = body

	return dump, nil
}

func dumpBody(r io.ReadCloser, maxBodySize int) (io.ReadCloser, []byte, error) {
	const truncatedMsg = "... truncated ..."

	if maxBodySize == 0 {
		return r, nil, nil
	}

	body, err := io.ReadAll(r)
	if err != nil {
		return nil, nil, fmt.Errorf("reading body: %w", err)
	}

	if err := r.Close(); err != nil {
		return nil, nil, fmt.Errorf("closing body: %w", err)
	}

	if maxBodySize == -1 {
		maxBodySize = len(body)
	}

	if len(body) == 0 || maxBodySize <= 0 {
		return io.NopCloser(bytes.NewReader(nil)), nil, nil
	}

	// dump the response body with a truncated copy of the body
	bodyBuf := bytes.NewBuffer(body)
	if len(body) > maxBodySize {
		bodyBuf.Truncate(maxBodySize)
	}

	dump := make([]byte, 0, bodyBuf.Len()+len(truncatedMsg))
	dump = append(dump, bodyBuf.Bytes()...)

	// append truncated message if the body was truncated
	if len(body) > maxBodySize {
		dump = append(dump, truncatedMsg...)
	}

	return io.NopCloser(bytes.NewReader(body)), dump, nil
}

func s2b(s string) []byte {
	if s == "" {
		return nil
	}

	return unsafe.Slice(unsafe.StringData(s), len(s)) //nolint:gosec // it's safe
}

func b2s(b []byte) string {
	if len(b) == 0 {
		return ""
	}

	return unsafe.String(unsafe.SliceData(b), len(b)) //nolint:gosec // it's safe
}
