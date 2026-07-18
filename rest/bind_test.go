package rest

import (
	"bytes"
	"context"
	"net/http"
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
