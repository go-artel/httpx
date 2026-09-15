package bodybuf_test

import (
	"bytes"
	"errors"
	"io"
	"strings"
	"testing"
	"testing/iotest"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/go-artel/httpx/internal/bodybuf"
)

func TestBody(t *testing.T) {
	t.Parallel()

	t.Run("read", func(t *testing.T) {
		t.Parallel()

		b := bodybuf.New([]byte("hello world"))
		require.Equal(t, 11, b.Len())

		p := make([]byte, 5)
		n, err := b.Read(p)
		require.NoError(t, err)
		assert.Equal(t, 5, n)
		assert.Equal(t, "hello", string(p))
		assert.Equal(t, " world", string(b.Bytes()))
		assert.Equal(t, 6, b.Len())

		rest, err := io.ReadAll(b)
		require.NoError(t, err)
		assert.Equal(t, " world", string(rest))

		n, err = b.Read(p)
		require.ErrorIs(t, err, io.EOF)
		assert.Zero(t, n)
		assert.Empty(t, b.Bytes())
		require.NoError(t, b.Close())
	})

	t.Run("write to", func(t *testing.T) {
		t.Parallel()

		b := bodybuf.New([]byte("hello world"))
		_, _ = b.Read(make([]byte, 6))

		var sink bytes.Buffer
		n, err := b.WriteTo(&sink)
		require.NoError(t, err)
		assert.EqualValues(t, 5, n)
		assert.Equal(t, "world", sink.String())
		assert.Zero(t, b.Len())

		n, err = b.WriteTo(&sink)
		require.NoError(t, err)
		assert.Zero(t, n)
	})

	t.Run("empty", func(t *testing.T) {
		t.Parallel()

		b := bodybuf.New(nil)
		data, err := io.ReadAll(b)
		require.NoError(t, err)
		assert.Empty(t, data)
	})
}

func TestReadAll(t *testing.T) {
	// not parallel: AllocsPerRun below must not run alongside other subtests

	payload := strings.Repeat("abcdefghij", 200) // 2000 bytes

	tests := []struct {
		name     string
		reader   func() io.Reader
		sizeHint int64
		limit    int64
		want     string
	}{
		{
			name: "unknown size, no limit", reader: func() io.Reader { return strings.NewReader(payload) },
			sizeHint: -1, limit: -1, want: payload,
		},
		{
			name: "exact hint, no limit", reader: func() io.Reader { return strings.NewReader(payload) },
			sizeHint: 2000, limit: -1, want: payload,
		},
		{
			name: "hint too small", reader: func() io.Reader { return strings.NewReader(payload) },
			sizeHint: 10, limit: -1, want: payload,
		},
		{
			name: "hint too large", reader: func() io.Reader { return strings.NewReader(payload) },
			sizeHint: 1 << 30, limit: -1, want: payload,
		},
		{
			name: "limit below size", reader: func() io.Reader { return strings.NewReader(payload) },
			sizeHint: 2000, limit: 100, want: payload[:100],
		},
		{
			name: "limit above size", reader: func() io.Reader { return strings.NewReader(payload) },
			sizeHint: 2000, limit: 5000, want: payload,
		},
		{
			name: "zero limit", reader: func() io.Reader { return strings.NewReader(payload) },
			sizeHint: 2000, limit: 0, want: "",
		},
		{
			name: "one byte reads", reader: func() io.Reader { return iotest.OneByteReader(strings.NewReader(payload)) },
			sizeHint: 2000, limit: 700, want: payload[:700],
		},
		{
			name: "data with EOF", reader: func() io.Reader { return iotest.DataErrReader(strings.NewReader(payload)) },
			sizeHint: 0, limit: -1, want: payload,
		},
		{
			name: "empty", reader: func() io.Reader { return strings.NewReader("") },
			sizeHint: 0, limit: -1, want: "",
		},
		{
			name: "buffered body", reader: func() io.Reader { return bodybuf.New([]byte(payload)) },
			sizeHint: 0, limit: -1, want: payload,
		},
		{
			name: "buffered body with limit", reader: func() io.Reader { return bodybuf.New([]byte(payload)) },
			sizeHint: 0, limit: 3, want: payload[:3],
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			got, err := bodybuf.ReadAll(tt.reader(), tt.sizeHint, tt.limit)
			require.NoError(t, err)
			assert.Equal(t, tt.want, string(got))
		})
	}

	t.Run("read error", func(t *testing.T) {
		t.Parallel()

		errBoom := errors.New("boom")
		got, err := bodybuf.ReadAll(iotest.ErrReader(errBoom), 0, -1)
		require.ErrorIs(t, err, errBoom)
		assert.Empty(t, got)

		got, err = bodybuf.ReadAll(io.MultiReader(strings.NewReader("partial"), iotest.ErrReader(errBoom)), 0, -1)
		require.ErrorIs(t, err, errBoom)
		assert.Equal(t, "partial", string(got))
	})

	t.Run("buffered body is consumed without copying", func(t *testing.T) {
		t.Parallel()

		data := []byte(payload)
		b := bodybuf.New(data)

		got, err := bodybuf.ReadAll(b, 0, 10)
		require.NoError(t, err)
		assert.Same(t, &data[0], &got[0])
		assert.Equal(t, payload[10:], string(b.Bytes()))
	})

	t.Run("truthful hint allocates once", func(t *testing.T) {
		r := strings.NewReader(payload) // reused: its own allocation must not count

		allocs := testing.AllocsPerRun(100, func() {
			r.Reset(payload)
			_, _ = bodybuf.ReadAll(r, 2000, -1)
		})
		assert.InDelta(t, 1.0, allocs, 0)

		allocs = testing.AllocsPerRun(100, func() {
			r.Reset(payload)
			_, _ = bodybuf.ReadAll(r, 1<<30, 2001)
		})
		assert.InDelta(t, 1.0, allocs, 0)
	})
}
