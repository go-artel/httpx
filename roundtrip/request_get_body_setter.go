package roundtrip

import (
	"bytes"
	"fmt"
	"io"
	"net/http"
	"reflect"
	"strings"

	"github.com/go-artel/httpx/internal/bodybuf"
)

// RequestGetBodySetter function wraps an existing http.RoundTripper and sets GetBody function to request if needed.
// RequestGetBodySetter will read the entire body into memory if it can't get body without consuming it.
// Is useful when you need to proxying to http2 server.
// Can be used to avoid "http2: Transport: cannot retry err [http2: Transport received Server's
// graceful shutdown GOAWAY] after Request.Body was written; define Request.GetBody to avoid this error"
//
// GetBody defines an optional func to return a new copy of
// Body. It is used for client requests when a redirect requires
// reading the body more than once. Use of GetBody still
// requires setting Body.
func RequestGetBodySetter(next http.RoundTripper) http.RoundTripper {
	fn := func(req *http.Request) (*http.Response, error) {
		newReq, err := newReqWithGetBody(req)
		if err != nil {
			closeRequestBody(req)

			return nil, err
		}

		return next.RoundTrip(newReq)
	}

	return Func(fn)
}

func newReqWithGetBody(req *http.Request) (*http.Request, error) {
	if req.GetBody != nil {
		return req, nil
	}

	// according to RoundTripper spec, we shouldn't modify the origin request
	req = req.Clone(req.Context())

	if setReusableBodyGetter(req) {
		return req, nil
	}

	return setBufferedBodyGetter(req)
}

func setReusableBodyGetter(req *http.Request) bool {
	if req.Body == nil || req.Body == http.NoBody {
		req.GetBody = func() (io.ReadCloser, error) {
			return http.NoBody, nil
		}

		return true
	}

	return setReaderFieldBodyGetter(req)
}

func setReaderFieldBodyGetter(req *http.Request) bool {
	val := reflect.ValueOf(req.Body)
	if val.Kind() != reflect.Struct {
		return false
	}

	readerField := val.FieldByName("Reader")
	if !readerField.IsValid() {
		return false
	}

	switch v := readerField.Interface().(type) {
	case *bytes.Buffer:
		buf := v.Bytes()
		req.GetBody = func() (io.ReadCloser, error) {
			r := bytes.NewReader(buf)
			return io.NopCloser(r), nil
		}
	case *bytes.Reader:
		snapshot := *v
		req.GetBody = func() (io.ReadCloser, error) {
			r := snapshot
			return io.NopCloser(&r), nil
		}
	case *strings.Reader:
		snapshot := *v
		req.GetBody = func() (io.ReadCloser, error) {
			r := snapshot
			return io.NopCloser(&r), nil
		}
	default:
		return false
	}

	return true
}

// setBufferedBodyGetter buffers the body in memory; a body already buffered
// by another httpx round tripper is reused without copying.
func setBufferedBodyGetter(req *http.Request) (*http.Request, error) {
	buf, err := bodybuf.ReadAll(req.Body, req.ContentLength, -1)
	if err != nil {
		return nil, fmt.Errorf("failed to read body: %w", err)
	}

	if err := req.Body.Close(); err != nil {
		return nil, fmt.Errorf("failed to close body: %w", err)
	}

	req.Body = bodybuf.New(buf)
	req.GetBody = func() (io.ReadCloser, error) {
		return bodybuf.New(buf), nil
	}

	return req, nil
}
