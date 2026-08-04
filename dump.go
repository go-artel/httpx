package httpx

import (
	"bytes"
	"fmt"
	"io"
	"math"
	"net/http"
	"net/http/httputil"
	"unsafe"
)

// DumpRequest dumps req in its HTTP/1.x wire representation. Headers are always
// dumped; maxBodySize controls only the body: 0 omits it, -1 dumps it in full,
// a positive value truncates the dumped body to maxBodySize bytes, and any other
// negative value behaves like 0. At most maxBodySize+1 bytes of the body are read
// into memory (all of it for -1) and req.Body is replaced with a reader that
// still yields the original data.
func DumpRequest(req *http.Request, maxBodySize int) ([]byte, error) {
	dump, err := httputil.DumpRequest(req, maxBodySize == -1)
	if err != nil {
		closeBody(req.Body)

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

// DumpResponse dumps resp in its HTTP/1.x wire representation. Headers are
// always dumped; maxBodySize controls only the body: 0 omits it, -1 dumps it in
// full, a positive value truncates the dumped body to maxBodySize bytes, and any
// other negative value behaves like 0. At most maxBodySize+1 bytes of the body
// are read into memory (all of it for -1) and resp.Body is replaced with a
// reader that still yields the original data.
func DumpResponse(resp *http.Response, maxBodySize int) ([]byte, error) {
	dump, err := httputil.DumpResponse(resp, maxBodySize == -1)
	if err != nil {
		closeBody(resp.Body)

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

// dumpBody reads at most maxBodySize+1 bytes of r (all of it for -1) and returns
// a replacement body that still yields the original data alongside the dump
// text. http.NoBody is passed through untouched so client requests stay
// non-chunked; closing a partially buffered replacement closes r.
func dumpBody(r io.ReadCloser, maxBodySize int) (io.ReadCloser, []byte, error) {
	const truncatedMsg = "... truncated ..."

	if r == nil || r == http.NoBody || maxBodySize == 0 || maxBodySize < -1 {
		return r, nil, nil
	}

	if maxBodySize == -1 {
		body, err := io.ReadAll(r)
		if err != nil {
			_ = r.Close() //nolint:errcheck // the read error is the one worth reporting

			return nil, nil, fmt.Errorf("reading body: %w", err)
		}

		if err := r.Close(); err != nil {
			return nil, nil, fmt.Errorf("closing body: %w", err)
		}

		if len(body) == 0 {
			return http.NoBody, nil, nil
		}

		return io.NopCloser(bytes.NewReader(body)), bytes.Clone(body), nil
	}

	readLimit := int64(maxBodySize) + 1
	if readLimit < 0 { // maxBodySize+1 overflowed
		readLimit = math.MaxInt64
	}

	prefix, err := io.ReadAll(io.LimitReader(r, readLimit))
	if err != nil {
		_ = r.Close() //nolint:errcheck // the read error is the one worth reporting

		return nil, nil, fmt.Errorf("reading body: %w", err)
	}

	// the entire body fit into the prefix
	if len(prefix) <= maxBodySize {
		if err := r.Close(); err != nil {
			return nil, nil, fmt.Errorf("closing body: %w", err)
		}

		if len(prefix) == 0 {
			return http.NoBody, nil, nil
		}

		return io.NopCloser(bytes.NewReader(prefix)), bytes.Clone(prefix), nil
	}

	dump := make([]byte, 0, maxBodySize+len(truncatedMsg))
	dump = append(dump, prefix[:maxBodySize]...)
	dump = append(dump, truncatedMsg...)

	restored := stitchedBody{
		Reader: io.MultiReader(bytes.NewReader(prefix), r),
		Closer: r,
	}

	return restored, dump, nil
}

// stitchedBody replays the buffered prefix before the unread remainder of the
// original body and delegates Close to it.
type stitchedBody struct {
	io.Reader
	io.Closer
}

// closeBody releases a body abandoned by a failed dump; nothing downstream
// will get the chance to close it.
func closeBody(body io.ReadCloser) {
	if body != nil {
		_ = body.Close() //nolint:errcheck // the dump error is the one worth reporting
	}
}

func b2s(b []byte) string {
	if len(b) == 0 {
		return ""
	}

	return unsafe.String(unsafe.SliceData(b), len(b)) //nolint:gosec // it's safe
}
