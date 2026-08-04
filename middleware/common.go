package middleware

import (
	"bytes"
	"sync"
)

const instrumentationName = "github.com/go-artel/httpx/middleware"

var bufPool = sync.Pool{ //nolint:gochecknoglobals // is a buffer pool
	New: func() any {
		return bytes.NewBuffer(make([]byte, 0, 1024))
	},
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
