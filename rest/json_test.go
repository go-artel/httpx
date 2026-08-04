package rest

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestRenderJSON(t *testing.T) {
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		j := JSON{"key1": 1, "key2": "222"}
		RenderJSON(w, j)
	}))
	defer ts.Close()

	resp, err := http.Get(ts.URL)
	require.NoError(t, err)
	assert.Equal(t, http.StatusOK, resp.StatusCode)
	require.NoError(t, err)
	body, err := io.ReadAll(resp.Body)
	require.NoError(t, err)

	defer resp.Body.Close()

	assert.JSONEq(t, `{"key1":1,"key2":"222"}`+"\n", string(body))
	assert.Equal(t, "application/json; charset=utf-8", resp.Header.Get("Content-Type"))
}

func TestRenderJSONWithStatus(t *testing.T) {
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		j := JSON{"key1": 1, "key2": "222"}
		RenderJSONWithStatus(w, http.StatusCreated, j)
	}))
	defer ts.Close()

	resp, err := http.Get(ts.URL)
	require.NoError(t, err)
	assert.Equal(t, http.StatusCreated, resp.StatusCode)
	require.NoError(t, err)
	body, err := io.ReadAll(resp.Body)
	require.NoError(t, err)

	defer resp.Body.Close()

	assert.JSONEq(t, `{"key1":1,"key2":"222"}`+"\n", string(body))
	assert.Equal(t, "application/json; charset=utf-8", resp.Header.Get("Content-Type"))
}

func TestRenderJSONFromBytes(t *testing.T) {
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		RenderJSONFromBytes(w, []byte("some data"))
	}))
	defer ts.Close()

	resp, err := http.Get(ts.URL)
	require.NoError(t, err)
	assert.Equal(t, http.StatusOK, resp.StatusCode)
	body, err := io.ReadAll(resp.Body)
	require.NoError(t, err)

	defer resp.Body.Close()

	assert.Equal(t, "some data", string(body))
	assert.Equal(t, "application/json; charset=utf-8", resp.Header.Get("Content-Type"))
}

func TestRenderJSONWithHTML(t *testing.T) {
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		j := JSON{"key1": "val1", "key2": 2.0, "html": `<div> blah </div>`}
		RenderJSONWithHTML(w, j)
	}))
	defer ts.Close()

	j1 := JSON{"key1": "val1", "key2": 2.0, "html": `<div> blah </div>`}

	resp, err := http.Get(ts.URL)
	require.NoError(t, err)
	assert.Equal(t, http.StatusOK, resp.StatusCode)
	body, err := io.ReadAll(resp.Body)
	require.NoError(t, err)

	defer resp.Body.Close()
	j2 := JSON{}
	err = json.Unmarshal(body, &j2)
	require.NoError(t, err)

	assert.Equal(t, j1, j2)
	assert.Contains(t, string(body), `<div> blah </div>`, "SetEscapeHTML(false) must keep raw HTML in the wire form")
	assert.NotContains(t, string(body), `\u003c`)
	assert.Equal(t, "application/json; charset=utf-8", resp.Header.Get("Content-Type"))
}

func TestRenderJSONEscapesHTML(t *testing.T) {
	rec := httptest.NewRecorder()
	RenderJSON(rec, JSON{"html": `<div>`})

	assert.Contains(t, rec.Body.String(), `\u003cdiv`, "RenderJSON must escape HTML by default")
	assert.NotContains(t, rec.Body.String(), `<div>`)
}

func TestBindJSON(t *testing.T) {
	buf := func(obj any) *bytes.Buffer {
		b, _ := json.Marshal(obj)
		return bytes.NewBuffer(b)
	}

	t.Run("ok", func(t *testing.T) {
		type payload struct {
			Name string `json:"name"`
		}

		var got payload

		validate := func(_ context.Context, obj any) error {
			assert.Same(t, &got, obj)
			return nil
		}
		req, _ := http.NewRequest(http.MethodPost, "/", buf(payload{Name: "test"}))
		require.NoError(t, BindJSON(req, &got, validate))
		assert.Equal(t, payload{Name: "test"}, got, "the body must actually be decoded")
	})

	t.Run("validate error", func(t *testing.T) {
		reqObj := struct {
			Name string `json:"name"`
		}{
			Name: "test",
		}

		validate := func(ctx context.Context, obj any) error {
			return errors.New("some error")
		}
		req, _ := http.NewRequest(http.MethodPost, "/", buf(reqObj))
		assert.EqualError(t, BindJSON(req, &reqObj, validate), "some error")
	})
}

func TestRenderJSONWithStatusBodilessStatus(t *testing.T) {
	rec := httptest.NewRecorder()
	RenderJSONWithStatus(rec, http.StatusNoContent, JSON{"must": "not appear"})

	assert.Equal(t, http.StatusNoContent, rec.Code)
	assert.Empty(t, rec.Body.String(), "204 must not carry a body")
	assert.Empty(t, rec.Header().Get("Content-Type"))
}
