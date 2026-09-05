package middleware

import (
	"bytes"
	"net/http"
	"sync"
)

const instrumentationName = "github.com/go-artel/httpx/middleware"

var bufPool = sync.Pool{ //nolint:gochecknoglobals // is a buffer pool
	New: func() any {
		return bytes.NewBuffer(make([]byte, 0, 1024))
	},
}

// maxPooledBufCap bounds what goes back into bufPool: one huge response would
// otherwise park its buffer in the pool forever, turning it into a per-worker
// high-water-mark cache.
const maxPooledBufCap = 64 << 10

// dropEntityHeaders removes headers the handler set for the body it never
// wrote; an error status sent with a stale Content-Length truncates the
// response and forces net/http to close the connection.
func dropEntityHeaders(h http.Header) {
	h.Del("Content-Length")
	h.Del("Content-Encoding")
}

func putBuf(buf *bytes.Buffer) {
	if buf.Cap() <= maxPooledBufCap {
		bufPool.Put(buf)
	}
}

type bodyBuffer struct {
	mu sync.Mutex

	buf       *bytes.Buffer
	bytes     int
	truncated bool
	written   int
	limit     int
}

func (l *bodyBuffer) Write(b []byte) (int, error) {
	bytesLen := len(b)

	l.mu.Lock()
	defer l.mu.Unlock()

	l.bytes += bytesLen

	// zero limit (any negative limit but -1 behaves like 0) or already truncated
	if l.limit == 0 || l.limit < -1 || l.truncated {
		return len(b), nil
	}

	// no limit
	if l.limit == -1 {
		l.written += bytesLen
		return l.buf.Write(b)
	}

	// limit not reached
	if l.written+bytesLen <= l.limit {
		l.written += bytesLen
		return l.buf.Write(b)
	}

	// limit reached
	l.truncated = true
	written := l.limit - l.written

	if _, err := l.buf.Write(b[:written]); err != nil {
		return written, err
	}

	if _, err := l.buf.WriteString("... truncated ..."); err != nil {
		return written, err
	}

	return written, nil
}
