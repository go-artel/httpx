package middleware

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestNoCache(t *testing.T) {
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte("Hello, world!"))
	})

	wrappedHandler := NoCache(handler)

	rr := httptest.NewRecorder()
	req, err := http.NewRequest(http.MethodGet, "/", http.NoBody)
	require.NoError(t, err)

	wrappedHandler.ServeHTTP(rr, req)

	exp := []string{"no-store", "no-cache", "must-revalidate", "no-transform", "private", "max-age=0"}

	assert.Equal(t, http.StatusOK, rr.Code)
	assert.Equal(t, "Hello, world!", rr.Body.String())
	assert.ElementsMatch(t, exp, strings.Split(rr.Header().Get("Cache-Control"), ", "))
	assert.Equal(t, "no-cache", rr.Header().Get("Pragma"))
	assert.Equal(t, "Thu, 01 Jan 1970 00:00:00 GMT", rr.Header().Get("Expires"))
}
