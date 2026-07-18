package rest

import (
	"bytes"
	"context"
	"encoding/xml"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestRenderXML(t *testing.T) {
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		RenderXML(w, struct {
			XMLName struct{} `xml:"xml"`
			Key1    int      `xml:"key1"`
			Key2    string   `xml:"key2"`
		}{})
	}))
	defer ts.Close()

	resp, err := http.Get(ts.URL)
	require.NoError(t, err)
	assert.Equal(t, http.StatusOK, resp.StatusCode)
	require.NoError(t, err)
	body, err := io.ReadAll(resp.Body)
	require.NoError(t, err)

	defer resp.Body.Close()

	assert.Equal(t, xml.Header+`<xml><key1>0</key1><key2></key2></xml>`, string(body))
	assert.Equal(t, "application/xml; charset=utf-8", resp.Header.Get("Content-Type"))
}

func TestRenderXMLWithStatus(t *testing.T) {
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		RenderXMLWithStatus(w, http.StatusCreated, struct {
			XMLName struct{} `xml:"xml"`
			Key1    int      `xml:"key1"`
			Key2    string   `xml:"key2"`
		}{})
	}))
	defer ts.Close()

	resp, err := http.Get(ts.URL)
	require.NoError(t, err)
	assert.Equal(t, http.StatusCreated, resp.StatusCode)
	require.NoError(t, err)
	body, err := io.ReadAll(resp.Body)
	require.NoError(t, err)

	defer resp.Body.Close()

	assert.Equal(t, xml.Header+`<xml><key1>0</key1><key2></key2></xml>`, string(body))
	assert.Equal(t, "application/xml; charset=utf-8", resp.Header.Get("Content-Type"))
}

func TestRenderXMLFromBytes(t *testing.T) {
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		RenderXMLFromBytes(w, []byte("some data"))
	}))
	defer ts.Close()

	resp, err := http.Get(ts.URL)
	require.NoError(t, err)
	assert.Equal(t, http.StatusOK, resp.StatusCode)
	body, err := io.ReadAll(resp.Body)
	require.NoError(t, err)

	defer resp.Body.Close()

	assert.Equal(t, "some data", string(body))
	assert.Equal(t, "application/xml; charset=utf-8", resp.Header.Get("Content-Type"))
}

func TestBindXML(t *testing.T) {
	buf := func(obj any) *bytes.Buffer {
		b, _ := xml.Marshal(obj)
		return bytes.NewBuffer(b)
	}

	t.Run("ok", func(t *testing.T) {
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
		req, _ := http.NewRequest(http.MethodPost, "/", buf(payload{Key1: 1, Key2: "test"}))
		require.NoError(t, BindXML(req, &got, validate))
		assert.Equal(t, payload{Key1: 1, Key2: "test"}, got, "the body must actually be decoded")
	})

	t.Run("validate error", func(t *testing.T) {
		reqObj := struct {
			XMLName struct{} `xml:"xml"`
			Key1    int      `xml:"key1"`
			Key2    string   `xml:"key2"`
		}{
			Key1: 1,
			Key2: "test",
		}

		validate := func(ctx context.Context, obj any) error {
			return errors.New("some error")
		}
		req, _ := http.NewRequest(http.MethodPost, "/", buf(reqObj))
		assert.EqualError(t, BindXML(req, &reqObj, validate), "some error")
	})
}
