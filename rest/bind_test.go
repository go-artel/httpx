package rest

import (
	"bytes"
	"context"
	"encoding/json"
	"encoding/xml"
	"net/http"
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestBind(t *testing.T) {
	t.Run("json", func(t *testing.T) {
		buf := func(obj any) *bytes.Buffer {
			b, _ := json.Marshal(obj)
			return bytes.NewBuffer(b)
		}

		reqObj := struct {
			Name string `json:"name"`
		}{
			Name: "test",
		}

		validate := func(ctx context.Context, obj any) error {
			assert.Equal(t, &reqObj, obj)
			return nil
		}
		req, _ := http.NewRequest(http.MethodPost, "/", buf(reqObj))
		req.Header.Set("Content-Type", "application/json; charset=utf-8")
		assert.NoError(t, Bind(req, &reqObj, validate))
	})

	t.Run("xml", func(t *testing.T) {
		buf := func(obj any) *bytes.Buffer {
			b, _ := xml.Marshal(obj)
			return bytes.NewBuffer(b)
		}

		reqObj := struct {
			XMLName struct{} `xml:"xml"`
			Key1    int      `xml:"key1"`
			Key2    string   `xml:"key2"`
		}{
			Key1: 1,
			Key2: "test",
		}

		validate := func(ctx context.Context, obj any) error {
			assert.Equal(t, &reqObj, obj)
			return nil
		}
		req, _ := http.NewRequest(http.MethodPost, "/", buf(reqObj))
		req.Header.Set("Content-Type", "application/xml")
		assert.NoError(t, Bind(req, &reqObj, validate))
	})
}
