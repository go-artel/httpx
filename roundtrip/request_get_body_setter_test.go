package roundtrip

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"net/http"
	"reflect"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestRequestGetBodySetter(t *testing.T) {
	testString := "test body"
	testBytes := []byte(testString)
	testCases := []struct {
		name    string
		body    io.ReadCloser
		expType string
		expBody []byte
	}{
		{
			name:    "nil body",
			body:    nil,
			expType: fmt.Sprintf("%T", http.NoBody),
			expBody: []byte{},
		},
		{
			name:    "http.NoBody",
			body:    http.NoBody,
			expType: fmt.Sprintf("%T", http.NoBody),
			expBody: []byte{},
		},
		{
			name:    "*bytes.Buffer",
			body:    io.NopCloser(bytes.NewBuffer(testBytes)),
			expType: reflect.TypeFor[*bytes.Reader]().String(),
			expBody: testBytes,
		},
		{
			name:    "*bytes.Reader",
			body:    io.NopCloser(bytes.NewReader(testBytes)),
			expType: reflect.TypeFor[*bytes.Reader]().String(),
			expBody: testBytes,
		},
		{
			name:    "*strings.Reader",
			body:    io.NopCloser(strings.NewReader(testString)),
			expType: reflect.TypeFor[*strings.Reader]().String(),
			expBody: testBytes,
		},
		{
			name:    "*io.ReadSeekClose",
			body:    testReadSeekCloser{bytes.NewReader(testBytes)},
			expType: reflect.TypeFor[*bytes.Reader]().String(),
			expBody: testBytes,
		},
		{
			name:    "have to consume body",
			body:    testReader{buff: bytes.NewBuffer(testBytes)},
			expType: reflect.TypeFor[*bytes.Reader]().String(),
			expBody: testBytes,
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			rt := Func(func(r *http.Request) (*http.Response, error) {
				require.NotNil(t, r.GetBody)
				body, err := r.GetBody()
				require.NoError(t, err)
				b, err := io.ReadAll(body)
				require.NoError(t, err)
				assert.Equal(t, tc.expBody, b)

				if val := reflect.ValueOf(body); val.Kind() == reflect.Struct {
					if val.NumField() > 0 {
						require.Equal(t, tc.expType, reflect.TypeOf(val.Field(0).Interface()).String())
					} else {
						require.Equal(t, tc.expType, reflect.TypeOf(val.Interface()).String())
					}
				}

				return nil, nil
			})

			req := &http.Request{
				Body: tc.body,
			}

			_, err := RequestGetBodySetter(rt).RoundTrip(req)
			require.NoError(t, err)
		})
	}
}

func TestRequestGetBodySetterSeekableBodySurvivesClose(t *testing.T) {
	body := &seekableBody{r: bytes.NewReader([]byte("payload"))}

	var gotReq *http.Request

	next := Func(func(r *http.Request) (*http.Response, error) {
		gotReq = r

		b, err := io.ReadAll(r.Body)
		require.NoError(t, err)
		assert.Equal(t, "payload", string(b))
		require.NoError(t, r.Body.Close())

		return nil, nil
	})

	req := &http.Request{Body: body}
	_, err := RequestGetBodySetter(next).RoundTrip(req)
	require.NoError(t, err)
	require.NotNil(t, gotReq)
	require.NotNil(t, gotReq.GetBody)

	// GetBody must keep working after the transport consumed and closed the
	// body — that is the whole point of this middleware (h2 GOAWAY retries)
	rc1, err := gotReq.GetBody()
	require.NoError(t, err)
	rc2, err := gotReq.GetBody()
	require.NoError(t, err)

	b1, err := io.ReadAll(rc1)
	require.NoError(t, err)
	assert.Equal(t, "payload", string(b1))

	b2, err := io.ReadAll(rc2)
	require.NoError(t, err)
	assert.Equal(t, "payload", string(b2), "each GetBody call must return an independent reader")
}

func TestRequestGetBodySetterDoesNotMutateCallerRequest(t *testing.T) {
	req, err := http.NewRequest(http.MethodPost, "http://example.com", strings.NewReader("payload"))
	require.NoError(t, err)
	req.GetBody = nil

	origBody := req.Body

	var gotReq *http.Request

	next := Func(func(r *http.Request) (*http.Response, error) {
		gotReq = r
		return nil, nil
	})

	_, err = RequestGetBodySetter(next).RoundTrip(req)
	require.NoError(t, err)

	assert.Nil(t, req.GetBody, "GetBody must be set on a clone, not on the caller's request")
	assert.Equal(t, origBody, req.Body)
	require.NotNil(t, gotReq)
	assert.NotSame(t, req, gotReq)
	assert.NotNil(t, gotReq.GetBody)
}

func TestRequestGetBodySetterKeepsExistingGetBody(t *testing.T) {
	req, err := http.NewRequest(http.MethodPost, "http://example.com", strings.NewReader("payload"))
	require.NoError(t, err)
	require.NotNil(t, req.GetBody)

	var gotReq *http.Request

	next := Func(func(r *http.Request) (*http.Response, error) {
		gotReq = r
		return nil, nil
	})

	_, err = RequestGetBodySetter(next).RoundTrip(req)
	require.NoError(t, err)
	assert.Same(t, req, gotReq, "a request that already has GetBody must pass through untouched")
}

// seekableBody is an io.ReadSeekCloser that, like *os.File, fails after Close.
type seekableBody struct {
	r      *bytes.Reader
	closed bool
}

func (s *seekableBody) Read(p []byte) (int, error) {
	if s.closed {
		return 0, errors.New("read on closed body")
	}

	return s.r.Read(p)
}

func (s *seekableBody) Seek(offset int64, whence int) (int64, error) {
	if s.closed {
		return 0, errors.New("seek on closed body")
	}

	return s.r.Seek(offset, whence)
}

func (s *seekableBody) Close() error {
	s.closed = true

	return nil
}

type testReadSeekCloser struct {
	Buff *bytes.Reader
}

func (t testReadSeekCloser) Read(p []byte) (n int, err error) {
	return t.Buff.Read(p)
}

func (t testReadSeekCloser) Seek(offset int64, whence int) (int64, error) {
	return t.Buff.Seek(offset, whence)
}

func (t testReadSeekCloser) Close() error {
	return nil
}

type testReader struct {
	buff *bytes.Buffer
}

func (t testReader) Close() error {
	return nil
}

func (t testReader) Read(p []byte) (n int, err error) {
	return t.buff.Read(p)
}
