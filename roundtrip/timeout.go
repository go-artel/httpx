package roundtrip

import (
	"context"
	"io"
	"net/http"
	"time"

	"github.com/go-artel/httpx"
)

// Timeout function wraps an existing http.RoundTripper and adds timeout to it.
// The timeout covers the whole exchange including reading the response body:
// the request context is cancelled once timeout elapses, and the timer is
// released when the caller closes the response body. The middleware itself
// never closes the body.
//
// Protocol-upgrade (e.g. WebSocket) requests pass through with no timeout at
// all: cancelling the context would tear down the live connection, and a
// handshake-only timeout cannot be expressed through it — use
// http.Transport.ResponseHeaderTimeout for that.
func Timeout(timeout time.Duration) func(http.RoundTripper) http.RoundTripper {
	return func(next http.RoundTripper) http.RoundTripper {
		fn := func(req *http.Request) (*http.Response, error) {
			if httpx.IsUpgradeRequest(req) {
				return next.RoundTrip(req)
			}

			ctx, cancel := context.WithTimeout(req.Context(), timeout)

			resp, err := next.RoundTrip(req.WithContext(ctx))
			if err != nil {
				cancel()
				return nil, err
			}

			resp.Body = newCloseNotifierBody(resp.Body, cancel)

			return resp, nil
		}

		return Func(fn)
	}
}

// newCloseNotifierBody wraps body so that onClose fires on Close. The wrapper
// advertises io.Writer only when the underlying body implements it (a protocol
// switch), mirroring newWrappedBody in tracer.go.
func newCloseNotifierBody(body io.ReadCloser, onClose func()) io.ReadCloser {
	wrapped := &closeNotifierReadCloser{body: body, onClose: onClose}
	if _, ok := body.(io.Writer); ok {
		return &closeNotifierReadWriteCloser{closeNotifierReadCloser: wrapped}
	}

	return wrapped
}

var _ io.ReadCloser = (*closeNotifierReadCloser)(nil)

type closeNotifierReadCloser struct {
	onClose func()
	body    io.ReadCloser
}

func (c *closeNotifierReadCloser) Read(b []byte) (int, error) {
	// a nonconforming tripper may return no body; mirror Close's nil check
	// instead of panicking
	if c.body == nil {
		return 0, io.EOF
	}

	return c.body.Read(b)
}

func (c *closeNotifierReadCloser) Close() error {
	defer c.onClose()

	if c.body != nil {
		return c.body.Close()
	}

	return nil
}

var _ io.ReadWriteCloser = (*closeNotifierReadWriteCloser)(nil)

type closeNotifierReadWriteCloser struct {
	*closeNotifierReadCloser
}

func (c *closeNotifierReadWriteCloser) Write(p []byte) (int, error) {
	return c.body.(io.Writer).Write(p) //nolint:errcheck // the constructor guarantees the assertion
}
