package roundtrip

import (
	"context"
	"io"
	"net/http"
	"time"
)

// Timeout function wraps an existing http.RoundTripper and adds timeout to it.
// If timeout is reached, the request will be canceled and the response body will be closed.
func Timeout(timeout time.Duration) func(http.RoundTripper) http.RoundTripper {
	return func(next http.RoundTripper) http.RoundTripper {
		fn := func(req *http.Request) (*http.Response, error) {
			ctx, cancel := context.WithTimeout(req.Context(), timeout)

			resp, err := next.RoundTrip(req.WithContext(ctx))
			if err != nil {
				cancel()
				return nil, err
			}

			resp.Body = &closeNotifierReadCloser{
				body:    resp.Body,
				onClose: cancel,
			}

			return resp, nil
		}

		return Func(fn)
	}
}

var _ io.ReadCloser = (*closeNotifierReadCloser)(nil)

type closeNotifierReadCloser struct {
	onClose func()
	body    io.ReadCloser
}

var _ io.ReadWriteCloser = &closeNotifierReadCloser{}

func (c *closeNotifierReadCloser) Write(p []byte) (int, error) {
	return c.body.(io.Writer).Write(p) //nolint:errcheck // return err to caller
}

func (c *closeNotifierReadCloser) Read(b []byte) (int, error) {
	return c.body.Read(b)
}

func (c *closeNotifierReadCloser) Close() error {
	defer c.onClose()

	if c.body != nil {
		return c.body.Close()
	}

	return nil
}
