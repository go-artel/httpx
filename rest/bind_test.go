package rest

import (
	"bytes"
	"context"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestBind(t *testing.T) {
	t.Run("json", func(t *testing.T) {
		type payload struct {
			Name string `json:"name"`
		}

		var got payload

		validated := false
		validate := func(_ context.Context, obj any) error {
			validated = true
			assert.Same(t, &got, obj)

			return nil
		}

		req, _ := http.NewRequest(http.MethodPost, "/", bytes.NewBufferString(`{"name":"test"}`))
		req.Header.Set("Content-Type", "application/json; charset=utf-8")

		require.NoError(t, Bind(req, &got, validate))
		assert.Equal(t, payload{Name: "test"}, got, "the body must actually be decoded")
		assert.True(t, validated)
	})

	t.Run("xml", func(t *testing.T) {
		type payload struct {
			XMLName struct{} `xml:"xml"`
			Key1    int      `xml:"key1"`
			Key2    string   `xml:"key2"`
		}

		var got payload

		validate := func(_ context.Context, obj any) error {
			assert.Same(t, &got, obj)
			return nil
		}

		req, _ := http.NewRequest(http.MethodPost, "/", bytes.NewBufferString(`<xml><key1>1</key1><key2>test</key2></xml>`))
		req.Header.Set("Content-Type", "application/xml")

		require.NoError(t, Bind(req, &got, validate))
		assert.Equal(t, payload{Key1: 1, Key2: "test"}, got, "the body must actually be decoded")
	})
}

func TestBindContentTypeParsing(t *testing.T) {
	type payload struct {
		Amount int `json:"amount" xml:"amount"`
	}

	t.Run("media type parameter cannot smuggle another type", func(t *testing.T) {
		// multipart/form-data is CORS-safelisted: treating it as JSON because a
		// parameter merely contains "application/json" enables cross-site JSON
		// submission
		r, err := http.NewRequest(http.MethodPost, "/", strings.NewReader(`{"amount":42}`))
		require.NoError(t, err)
		r.Header.Set("Content-Type", "multipart/form-data; boundary=application/json")

		var p payload
		require.ErrorContains(t, Bind(r, &p), "unsupported content type")
	})

	t.Run("charset parameter is accepted", func(t *testing.T) {
		r, err := http.NewRequest(http.MethodPost, "/", strings.NewReader(`{"amount":42}`))
		require.NoError(t, err)
		r.Header.Set("Content-Type", "application/json; charset=utf-8")

		var p payload
		require.NoError(t, Bind(r, &p))
		assert.Equal(t, 42, p.Amount)
	})

	t.Run("text/xml is supported", func(t *testing.T) {
		r, err := http.NewRequest(http.MethodPost, "/", strings.NewReader(`<payload><amount>42</amount></payload>`))
		require.NoError(t, err)
		r.Header.Set("Content-Type", "text/xml")

		var p payload
		require.NoError(t, Bind(r, &p))
		assert.Equal(t, 42, p.Amount)
	})

	t.Run("missing content type is rejected", func(t *testing.T) {
		r, err := http.NewRequest(http.MethodPost, "/", strings.NewReader(`{"amount":42}`))
		require.NoError(t, err)

		var p payload
		require.ErrorContains(t, Bind(r, &p), "unsupported content type")
	})
}

func TestBindEmptyBody(t *testing.T) {
	type payload struct {
		Amount int `json:"amount" xml:"amount"`
	}

	t.Run("nil body does not panic", func(t *testing.T) {
		r, err := http.NewRequest(http.MethodPost, "http://localhost/", nil) //nolint:gocritic // nil body is the point
		require.NoError(t, err)
		r.Header.Set("Content-Type", "application/json")

		var p payload
		require.ErrorContains(t, Bind(r, &p), "empty request body")
	})

	t.Run("empty body yields a meaningful error", func(t *testing.T) {
		r, err := http.NewRequest(http.MethodPost, "/", http.NoBody)
		require.NoError(t, err)
		r.Header.Set("Content-Type", "application/json")

		var p payload
		bindErr := Bind(r, &p)
		require.ErrorContains(t, bindErr, "empty request body")
		require.ErrorIs(t, bindErr, io.EOF)
	})
}

func TestBindTrailingData(t *testing.T) {
	type payload struct {
		Amount int `json:"amount" xml:"amount"`
	}

	t.Run("JSON trailing value is rejected", func(t *testing.T) {
		r, err := http.NewRequest(http.MethodPost, "/", strings.NewReader(`{"amount":1}{"amount":9999}`))
		require.NoError(t, err)
		r.Header.Set("Content-Type", "application/json")

		var p payload
		require.ErrorContains(t, Bind(r, &p), "trailing data")
	})

	t.Run("JSON trailing garbage is rejected", func(t *testing.T) {
		r, err := http.NewRequest(http.MethodPost, "/", strings.NewReader(`{"amount":1}garbage`))
		require.NoError(t, err)
		r.Header.Set("Content-Type", "application/json")

		var p payload
		require.ErrorContains(t, Bind(r, &p), "trailing data")
	})

	t.Run("JSON trailing brackets are rejected", func(t *testing.T) {
		for _, body := range []string{
			`{"amount":1}}`,
			`{"amount":1}]`,
			`{"amount":1}}{"amount":9999}`,
			`{"amount":1}]garbage`,
			`{"amount":1}}}}}garbage`,
		} {
			r, err := http.NewRequest(http.MethodPost, "/", strings.NewReader(body))
			require.NoError(t, err)
			r.Header.Set("Content-Type", "application/json")

			var p payload
			require.ErrorContains(t, Bind(r, &p), "trailing data", "body: %s", body)
		}
	})

	t.Run("JSON scalar and array roots are fine", func(t *testing.T) {
		for _, body := range []string{`[1]`, `"s"`, `1`} {
			r, err := http.NewRequest(http.MethodPost, "/", strings.NewReader(body))
			require.NoError(t, err)
			r.Header.Set("Content-Type", "application/json")

			var v any
			require.NoError(t, Bind(r, &v), "body: %s", body)
		}
	})

	t.Run("JSON trailing whitespace is fine", func(t *testing.T) {
		r, err := http.NewRequest(http.MethodPost, "/", strings.NewReader("{\"amount\":1}\n\t "))
		require.NoError(t, err)
		r.Header.Set("Content-Type", "application/json")

		var p payload
		require.NoError(t, Bind(r, &p))
		assert.Equal(t, 1, p.Amount)
	})

	t.Run("XML second root element is rejected", func(t *testing.T) {
		r, err := http.NewRequest(http.MethodPost, "/", strings.NewReader(`<payload><amount>1</amount></payload><extra/>`))
		require.NoError(t, err)
		r.Header.Set("Content-Type", "application/xml")

		var p payload
		require.ErrorContains(t, Bind(r, &p), "trailing data")
	})

	t.Run("XML trailing garbage is rejected", func(t *testing.T) {
		r, err := http.NewRequest(http.MethodPost, "/", strings.NewReader(`<payload><amount>1</amount></payload>garbage`))
		require.NoError(t, err)
		r.Header.Set("Content-Type", "application/xml")

		var p payload
		require.ErrorContains(t, Bind(r, &p), "trailing data")
	})

	t.Run("XML epilogue comment and whitespace are fine", func(t *testing.T) {
		r, err := http.NewRequest(http.MethodPost, "/", strings.NewReader("<payload><amount>1</amount></payload>\n<!-- audit trail -->\n"))
		require.NoError(t, err)
		r.Header.Set("Content-Type", "text/xml")

		var p payload
		require.NoError(t, Bind(r, &p))
		assert.Equal(t, 1, p.Amount)
	})
}
