package roundtrip

import (
	"bytes"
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
