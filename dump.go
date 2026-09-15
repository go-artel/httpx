package httpx

import (
	"bytes"
	"fmt"
	"io"
	"math"
	"net/http"
	"net/http/httputil"
	"unsafe"

	"github.com/go-artel/httpx/internal/bodybuf"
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
		body, bodyDump, err := dumpBody(req.Body, req.ContentLength, maxBodySize)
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

	body, bodyDump, err := dumpBody(resp.Body, resp.ContentLength, maxBodySize)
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
// text. sizeHint is the expected body length (Content-Length; non-positive
// when unknown) and only sizes the read buffer. http.NoBody is passed through
// untouched so client requests stay non-chunked; a body buffered earlier in
// the chain is dumped in place without reading or copying it; closing a
// partially buffered replacement closes r.
func dumpBody(r io.ReadCloser, sizeHint int64, maxBodySize int) (io.ReadCloser, []byte, error) {
	if r == nil || r == http.NoBody || maxBodySize == 0 || maxBodySize < -1 {
		return r, nil, nil
	}

	if buffered, ok := r.(*bodybuf.Body); ok {
		return r, dumpBuffered(buffered.Bytes(), maxBodySize), nil
	}

	if maxBodySize == -1 {
		body, err := bodybuf.ReadAll(r, sizeHint, -1)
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

		return bodybuf.New(body), bytes.Clone(body), nil
	}

	readLimit := int64(maxBodySize) + 1
	if readLimit < 0 { // maxBodySize+1 overflowed
		readLimit = math.MaxInt64
	}

	prefix, err := bodybuf.ReadAll(r, sizeHint, readLimit)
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

		return bodybuf.New(prefix), bytes.Clone(prefix), nil
	}

	restored := stitchedBody{
		Reader: io.MultiReader(bytes.NewReader(prefix), r),
		Closer: r,
	}

	return restored, dumpBuffered(prefix, maxBodySize), nil
}

// dumpBuffered renders the dump text of an in-memory body: a copy of it when
// it fits maxBodySize (-1 for any size), the first maxBodySize bytes plus a
// truncation marker otherwise. The copy keeps the dump independent of the
// body the caller keeps reading.
func dumpBuffered(body []byte, maxBodySize int) []byte {
	const truncatedMsg = "... truncated ..."

	if maxBodySize == -1 || len(body) <= maxBodySize {
		if len(body) == 0 {
			return nil
		}

		return bytes.Clone(body)
	}

	dump := make([]byte, 0, maxBodySize+len(truncatedMsg))
	dump = append(dump, body[:maxBodySize]...)
	dump = append(dump, truncatedMsg...)

	return dump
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
