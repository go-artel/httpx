// Package bodybuf is the shared in-memory body used by every middleware and
// round tripper that has to buffer a request or response body. Buffering
// sites replace the body with a *Body and readers recognise it, so a body
// buffered once in a chain (size limiter, then logger, then dumper) is never
// read or copied again downstream.
package bodybuf

import (
	"io"
)

// minCap is the initial capacity when nothing is known about the body size;
// it matches io.ReadAll.
const minCap = 512

// maxSizeHint caps how much is preallocated from a Content-Length alone; the
// header is a claim the peer may never back with data.
const maxSizeHint = 1 << 20

// Body is an io.ReadCloser over an immutable byte slice. Close is a no-op:
// the bytes are owned by the garbage collector, never a pool, so slices
// handed out by Bytes and ReadAll stay valid for as long as they are
// referenced.
type Body struct {
	data []byte
	off  int
}

// New wraps data. The slice must not be modified afterwards: readers alias it.
func New(data []byte) *Body {
	return &Body{data: data}
}

// Read implements io.Reader.
func (b *Body) Read(p []byte) (int, error) {
	if b.off >= len(b.data) {
		return 0, io.EOF
	}

	n := copy(p, b.data[b.off:])
	b.off += n

	return n, nil
}

// WriteTo implements io.WriterTo so io.Copy moves the unread remainder in a
// single write.
func (b *Body) WriteTo(w io.Writer) (int64, error) {
	if b.off >= len(b.data) {
		return 0, nil
	}

	n, err := w.Write(b.data[b.off:])
	b.off += n

	return int64(n), err
}

// Close implements io.Closer; it never fails and leaves the body readable.
func (*Body) Close() error {
	return nil
}

// Bytes returns the unread remainder without consuming it. The slice aliases
// the body's storage and must not be modified.
func (b *Body) Bytes() []byte {
	return b.data[b.off:]
}

// Len returns the number of unread bytes.
func (b *Body) Len() int {
	return len(b.data) - b.off
}

// readAll consumes and returns the unread remainder, at most limit bytes when
// limit is non-negative.
func (b *Body) readAll(limit int64) []byte {
	data := b.Bytes()
	if limit >= 0 && int64(len(data)) > limit {
		data = data[:limit]
	}

	b.off += len(data)

	return data
}

// ReadAll reads r until EOF or until limit bytes were read (a negative limit
// reads everything). sizeHint is the expected body length, typically
// Content-Length, used to size the buffer up front; a non-positive hint means
// unknown. A *Body is consumed without copying: the returned slice aliases
// its storage. Like io.ReadAll, a successful read never reports io.EOF.
func ReadAll(r io.Reader, sizeHint, limit int64) ([]byte, error) {
	if b, ok := r.(*Body); ok {
		return b.readAll(limit), nil
	}

	buf := make([]byte, 0, initialCap(sizeHint, limit))

	for {
		if limit >= 0 && int64(len(buf)) >= limit {
			return buf, nil
		}

		if len(buf) == cap(buf) {
			buf = append(buf, 0)[:len(buf)]
		}

		end := cap(buf)
		if limit >= 0 && int64(end-len(buf)) > limit-int64(len(buf)) {
			end = len(buf) + int(limit-int64(len(buf)))
		}

		n, err := r.Read(buf[len(buf):end])
		buf = buf[:len(buf)+n]

		if err != nil {
			if err == io.EOF { //nolint:errorlint // io.Reader contract: EOF is returned unwrapped
				err = nil
			}

			return buf, err
		}
	}
}

// initialCap sizes the buffer so the common case, a truthful Content-Length,
// finishes in one allocation: one spare byte lets the EOF-probing read
// succeed without growing.
func initialCap(sizeHint, limit int64) int {
	capacity := int64(minCap)
	if sizeHint > 0 {
		capacity = min(sizeHint, maxSizeHint) + 1
	}

	if limit >= 0 && capacity > limit {
		capacity = limit
	}

	return int(capacity)
}
