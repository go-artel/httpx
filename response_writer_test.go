package httpx

import (
	"bufio"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/http/httptrace"
	"net/textproto"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestWrapResponseWriterDefaults(t *testing.T) {
	rec := httptest.NewRecorder()
	w := NewWrapResponseWriter(rec, 1)

	assert.Equal(t, http.StatusOK, w.Status())
	assert.False(t, w.Written())
	assert.Zero(t, w.BytesWritten())
	require.NoError(t, w.Error())
}

func TestWrapResponseWriterWriteHeader(t *testing.T) {
	rec := httptest.NewRecorder()
	w := NewWrapResponseWriter(rec, 1)

	w.WriteHeader(http.StatusNoContent)

	assert.Equal(t, http.StatusNoContent, w.Status())
	assert.True(t, w.Written())
	assert.Equal(t, http.StatusNoContent, rec.Code)

	// subsequent calls must not override the already written status
	w.WriteHeader(http.StatusInternalServerError)
	assert.Equal(t, http.StatusNoContent, w.Status())
}

func TestWrapResponseWriterInformationalStatus(t *testing.T) {
	// httptest.ResponseRecorder does not model interim responses, so a real
	// server is needed to observe both the 1xx line and the final status
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ww := NewWrapResponseWriter(w, r.ProtoMajor)
		ww.Header().Add("Link", "</style.css>; rel=preload")
		ww.WriteHeader(http.StatusEarlyHints)

		assert.False(t, ww.Written())
		assert.Equal(t, http.StatusOK, ww.Status())

		ww.WriteHeader(http.StatusNotFound)
		_, _ = ww.Write([]byte("nope"))

		assert.True(t, ww.Written())
		assert.Equal(t, http.StatusNotFound, ww.Status())
	}))
	defer srv.Close()

	var interim []int
	ctx := httptrace.WithClientTrace(t.Context(), &httptrace.ClientTrace{
		Got1xxResponse: func(code int, _ textproto.MIMEHeader) error {
			interim = append(interim, code)
			return nil
		},
	})

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, srv.URL, http.NoBody)
	require.NoError(t, err)

	resp, err := srv.Client().Do(req)
	require.NoError(t, err)
	defer resp.Body.Close()

	assert.Equal(t, []int{http.StatusEarlyHints}, interim)
	assert.Equal(t, http.StatusNotFound, resp.StatusCode)
}

func TestWrapResponseWriterSwitchingProtocolsLatches(t *testing.T) {
	rec := httptest.NewRecorder()
	w := NewWrapResponseWriter(rec, 1)

	w.WriteHeader(http.StatusSwitchingProtocols)

	assert.True(t, w.Written())
	assert.Equal(t, http.StatusSwitchingProtocols, w.Status())
}

func TestWrapResponseWriterWrite(t *testing.T) {
	rec := httptest.NewRecorder()
	w := NewWrapResponseWriter(rec, 1)

	n, err := w.Write([]byte("hello"))
	require.NoError(t, err)
	assert.Equal(t, 5, n)

	assert.Equal(t, http.StatusOK, w.Status())
	assert.True(t, w.Written())
	assert.Equal(t, 5, w.BytesWritten())
	assert.Equal(t, "hello", rec.Body.String())
}

func TestWrapResponseWriterTee(t *testing.T) {
	rec := httptest.NewRecorder()
	w := NewWrapResponseWriter(rec, 1)

	var tee strings.Builder

	w.Tee(&tee)

	_, err := w.Write([]byte("hello"))
	require.NoError(t, err)

	assert.Equal(t, 5, w.BytesWritten())
	assert.Equal(t, "hello", rec.Body.String())
	assert.Equal(t, "hello", tee.String())
}

func TestWrapResponseWriterWriteErrors(t *testing.T) {
	t.Run("proxied writer error is recorded", func(t *testing.T) {
		errWrite := errors.New("write failed")
		w := NewWrapResponseWriter(&errorWriter{err: errWrite}, 1)

		_, err := w.Write([]byte("hello"))
		require.ErrorIs(t, err, errWrite)
		require.ErrorIs(t, w.Error(), errWrite)
	})

	t.Run("tee writer error is recorded", func(t *testing.T) {
		errTee := errors.New("tee failed")
		w := NewWrapResponseWriter(httptest.NewRecorder(), 1)
		w.Tee(failingWriter{err: errTee})

		_, err := w.Write([]byte("hello"))
		require.ErrorIs(t, err, errTee)
		require.ErrorIs(t, w.Error(), errTee)
	})
}

func TestWrapResponseWriterFlush(t *testing.T) {
	rec := httptest.NewRecorder()
	w := NewWrapResponseWriter(rec, 1)

	fl, ok := w.(http.Flusher)
	require.True(t, ok)

	fl.Flush()

	assert.True(t, w.Written())
	assert.True(t, rec.Flushed)
}

func TestWrapResponseWriterHijack(t *testing.T) {
	errHijack := errors.New("hijack failed")
	rec := &fancyRecorder{ResponseRecorder: httptest.NewRecorder(), hijackErr: errHijack}
	w := NewWrapResponseWriter(rec, 1)

	hj, ok := w.(http.Hijacker)
	require.True(t, ok)

	_, _, err := hj.Hijack()
	require.ErrorIs(t, err, errHijack)
}

func TestWrapResponseWriterReadFrom(t *testing.T) {
	t.Run("without tee", func(t *testing.T) {
		rec := &fancyRecorder{ResponseRecorder: httptest.NewRecorder()}
		w := NewWrapResponseWriter(rec, 1)

		rf, ok := w.(io.ReaderFrom)
		require.True(t, ok)

		n, err := rf.ReadFrom(strings.NewReader("hello world"))
		require.NoError(t, err)
		assert.EqualValues(t, 11, n)

		assert.Equal(t, 11, w.BytesWritten())
		assert.True(t, w.Written())
		assert.Equal(t, "hello world", rec.Body.String())
	})

	t.Run("with tee bytes are counted once", func(t *testing.T) {
		rec := &fancyRecorder{ResponseRecorder: httptest.NewRecorder()}
		w := NewWrapResponseWriter(rec, 1)

		var tee strings.Builder

		w.Tee(&tee)

		rf, ok := w.(io.ReaderFrom)
		require.True(t, ok)

		n, err := rf.ReadFrom(strings.NewReader("hello world"))
		require.NoError(t, err)
		assert.EqualValues(t, 11, n)

		assert.Equal(t, 11, w.BytesWritten())
		assert.Equal(t, "hello world", rec.Body.String())
		assert.Equal(t, "hello world", tee.String())
	})

	t.Run("error is recorded", func(t *testing.T) {
		errReadFrom := errors.New("read from failed")
		rec := &fancyRecorder{ResponseRecorder: httptest.NewRecorder(), readFromErr: errReadFrom}
		w := NewWrapResponseWriter(rec, 1)

		rf, ok := w.(io.ReaderFrom)
		require.True(t, ok)

		n, err := rf.ReadFrom(strings.NewReader("hello world"))
		require.ErrorIs(t, err, errReadFrom)
		assert.EqualValues(t, 3, n)

		assert.Equal(t, 3, w.BytesWritten())
		require.ErrorIs(t, w.Error(), errReadFrom)
	})
}

func TestWrapResponseWriterHTTP2Push(t *testing.T) {
	errPush := errors.New("push failed")
	rec := &pushRecorder{ResponseRecorder: httptest.NewRecorder(), pushErr: errPush}
	w := NewWrapResponseWriter(rec, 2)

	ps, ok := w.(http.Pusher)
	require.True(t, ok)

	require.ErrorIs(t, ps.Push("/asset.css", nil), errPush)
}

func TestWrapResponseWriterUnwrap(t *testing.T) {
	rec := httptest.NewRecorder()
	w := NewWrapResponseWriter(rec, 1)

	assert.Same(t, rec, w.Unwrap().(*httptest.ResponseRecorder))
}

func TestNewWrapResponseWriterVariants(t *testing.T) {
	tests := []struct {
		name         string
		writer       http.ResponseWriter
		protoMajor   int
		wantFlusher  bool
		wantHijacker bool
		wantReadFrom bool
		wantPusher   bool
	}{
		{
			name:       "plain writer",
			writer:     plainWriter{httptest.NewRecorder()},
			protoMajor: 1,
		},
		{
			name:        "flusher only",
			writer:      httptest.NewRecorder(),
			protoMajor:  1,
			wantFlusher: true,
		},
		{
			name:         "http1 fancy writer",
			writer:       &fancyRecorder{ResponseRecorder: httptest.NewRecorder()},
			protoMajor:   1,
			wantFlusher:  true,
			wantHijacker: true,
			wantReadFrom: true,
		},
		{
			name:        "http2 flusher",
			writer:      httptest.NewRecorder(),
			protoMajor:  2,
			wantFlusher: true,
		},
		{
			name:        "http2 fancy writer",
			writer:      &pushRecorder{ResponseRecorder: httptest.NewRecorder()},
			protoMajor:  2,
			wantFlusher: true,
			wantPusher:  true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			w := NewWrapResponseWriter(tt.writer, tt.protoMajor)

			_, fl := w.(http.Flusher)
			assert.Equal(t, tt.wantFlusher, fl, "http.Flusher")

			_, hj := w.(http.Hijacker)
			assert.Equal(t, tt.wantHijacker, hj, "http.Hijacker")

			_, rf := w.(io.ReaderFrom)
			assert.Equal(t, tt.wantReadFrom, rf, "io.ReaderFrom")

			_, ps := w.(http.Pusher)
			assert.Equal(t, tt.wantPusher, ps, "http.Pusher")
		})
	}
}

// plainWriter hides the optional interfaces of the wrapped writer.
type plainWriter struct {
	http.ResponseWriter
}

// fancyRecorder implements http.Flusher, http.Hijacker and io.ReaderFrom on top
// of httptest.ResponseRecorder.
type fancyRecorder struct {
	*httptest.ResponseRecorder
	hijackErr   error
	readFromErr error
}

func (f *fancyRecorder) Hijack() (net.Conn, *bufio.ReadWriter, error) {
	return nil, nil, f.hijackErr
}

func (f *fancyRecorder) ReadFrom(r io.Reader) (int64, error) {
	if f.readFromErr != nil {
		return 3, f.readFromErr
	}

	return io.Copy(f.ResponseRecorder, r)
}

// pushRecorder implements http.Pusher on top of httptest.ResponseRecorder.
type pushRecorder struct {
	*httptest.ResponseRecorder
	pushErr error
}

func (p *pushRecorder) Push(string, *http.PushOptions) error {
	return p.pushErr
}

// errorWriter fails every Write with the configured error.
type errorWriter struct {
	err error
}

func (e *errorWriter) Header() http.Header {
	return http.Header{}
}

func (e *errorWriter) Write([]byte) (int, error) {
	return 0, e.err
}

func (e *errorWriter) WriteHeader(int) {}

// failingWriter fails every Write with the configured error.
type failingWriter struct {
	err error
}

func (f failingWriter) Write([]byte) (int, error) {
	return 0, f.err
}
