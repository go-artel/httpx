package semconv

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/codes"
)

func TestServerRequestAttrs(t *testing.T) {
	got := make(chan *http.Request, 1)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got <- r
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()

	srvURL, err := url.Parse(srv.URL)
	require.NoError(t, err)
	srvPort, err := strconv.Atoi(srvURL.Port())
	require.NoError(t, err)

	resp, err := srv.Client().Get(srv.URL)
	require.NoError(t, err)
	require.NoError(t, resp.Body.Close())

	req := <-got
	peer, peerPort := splitHostPort(req.RemoteAddr)

	const clientIP = "127.0.0.5"
	req.Header.Set("X-Forwarded-For", clientIP)

	assert.ElementsMatch(t, []attribute.KeyValue{
		attribute.String("http.request.method", "GET"),
		attribute.String("url.scheme", "http"),
		attribute.String("server.address", srvURL.Hostname()),
		attribute.Int("server.port", srvPort),
		attribute.String("network.peer.address", peer),
		attribute.Int("network.peer.port", peerPort),
		attribute.String("user_agent.original", "Go-http-client/1.1"),
		attribute.String("client.address", clientIP),
		attribute.String("url.path", "/"),
		attribute.String("network.protocol.version", "1.1"),
	}, ServerRequestAttrs(req))
}

func TestServerRequestAttrsClientIPFallsBackToPeer(t *testing.T) {
	req := &http.Request{
		Method:     http.MethodGet,
		Host:       "example.com",
		RemoteAddr: "127.0.0.9:3456",
		Proto:      "HTTP/1.1",
		URL:        &url.URL{Path: "/x"},
	}

	attrs := ServerRequestAttrs(req)
	assert.Contains(t, attrs, attribute.String("client.address", "127.0.0.9"))
	assert.Contains(t, attrs, attribute.String("network.peer.address", "127.0.0.9"))
}

func TestServerRequestAttrsMinimal(t *testing.T) {
	req := new(http.Request)

	var got []attribute.KeyValue
	require.NotPanics(t, func() { got = ServerRequestAttrs(req) })
	assert.ElementsMatch(t, []attribute.KeyValue{
		attribute.String("http.request.method", "_OTHER"),
		attribute.String("url.scheme", "http"),
		attribute.String("server.address", ""),
	}, got)
}

func TestClientRequestAttrsHTTPS(t *testing.T) {
	req := &http.Request{
		Method: http.MethodGet,
		URL:    &url.URL{Scheme: "https", Host: "127.0.0.1:443", Path: "/resource"},
		Proto:  "HTTP/1.1",
	}

	assert.ElementsMatch(t, []attribute.KeyValue{
		attribute.String("http.request.method", "GET"),
		attribute.String("url.full", "https://127.0.0.1:443/resource"),
		attribute.String("server.address", "127.0.0.1"),
		attribute.String("network.protocol.version", "1.1"),
	}, ClientRequestAttrs(req))
}

func TestClientRequestAttrsStripsCredentials(t *testing.T) {
	req := &http.Request{
		Method: http.MethodGet,
		URL: &url.URL{
			Scheme: "http",
			Host:   "127.0.0.1:8080",
			Path:   "/resource",
			User:   url.UserPassword("alice", "secret"),
		},
		Proto: "HTTP/1.1",
	}

	attrs := ClientRequestAttrs(req)
	assert.Contains(t, attrs, attribute.String("url.full", "http://127.0.0.1:8080/resource"))
	assert.Contains(t, attrs, attribute.Int("server.port", 8080))
	// The userinfo removed while rendering url.full is restored on the request.
	assert.Equal(t, url.UserPassword("alice", "secret"), req.URL.User)
}

func TestClientRequestAttrsMethodNormalization(t *testing.T) {
	t.Run("non-standard method", func(t *testing.T) {
		req := &http.Request{
			Method: "purge",
			URL:    &url.URL{Scheme: "http", Host: "example.com"},
			Proto:  "HTTP/1.1",
		}

		attrs := ClientRequestAttrs(req)
		assert.Contains(t, attrs, attribute.String("http.request.method", "_OTHER"))
		assert.Contains(t, attrs, attribute.String("http.request.method_original", "purge"))
	})

	t.Run("lowercase standard method", func(t *testing.T) {
		req := &http.Request{
			Method: "get",
			URL:    &url.URL{Scheme: "http", Host: "example.com"},
			Proto:  "HTTP/1.1",
		}

		attrs := ClientRequestAttrs(req)
		assert.Contains(t, attrs, attribute.String("http.request.method", "GET"))
		assert.Contains(t, attrs, attribute.String("http.request.method_original", "get"))
	})
}

func TestClientResponseAttrs(t *testing.T) {
	t.Run("success omits error.type", func(t *testing.T) {
		attrs := ClientResponseAttrs(&http.Response{StatusCode: http.StatusOK})
		assert.Equal(t, []attribute.KeyValue{
			attribute.Int("http.response.status_code", 200),
		}, attrs)
	})

	t.Run("error status adds error.type", func(t *testing.T) {
		attrs := ClientResponseAttrs(&http.Response{StatusCode: http.StatusInternalServerError})
		assert.ElementsMatch(t, []attribute.KeyValue{
			attribute.Int("http.response.status_code", 500),
			attribute.String("error.type", "500"),
		}, attrs)
	})
}

func TestServerStatus(t *testing.T) {
	tests := []struct {
		code   int
		status codes.Code
		hasMsg bool
	}{
		{0, codes.Error, true},
		{99, codes.Error, true},
		{100, codes.Unset, false},
		{200, codes.Unset, false},
		{204, codes.Unset, false},
		{301, codes.Unset, false},
		{400, codes.Unset, false},
		{404, codes.Unset, false},
		{499, codes.Unset, false},
		{500, codes.Error, false},
		{503, codes.Error, false},
		{599, codes.Error, false},
		{600, codes.Error, true},
	}

	for _, tt := range tests {
		t.Run(strconv.Itoa(tt.code), func(t *testing.T) {
			status, msg := ServerStatus(tt.code)
			assert.Equal(t, tt.status, status)
			assert.Equal(t, tt.hasMsg, msg != "")
		})
	}
}

func TestClientStatus(t *testing.T) {
	tests := []struct {
		code   int
		status codes.Code
		hasMsg bool
	}{
		{0, codes.Error, true},
		{99, codes.Error, true},
		{100, codes.Unset, false},
		{200, codes.Unset, false},
		{399, codes.Unset, false},
		{400, codes.Error, false},
		{404, codes.Error, false},
		{499, codes.Error, false},
		{500, codes.Error, false},
		{599, codes.Error, false},
		{600, codes.Error, true},
	}

	for _, tt := range tests {
		t.Run(strconv.Itoa(tt.code), func(t *testing.T) {
			status, msg := ClientStatus(tt.code)
			assert.Equal(t, tt.status, status)
			assert.Equal(t, tt.hasMsg, msg != "")
		})
	}
}

func TestMethodAttrs(t *testing.T) {
	assert.Equal(t, "GET", Method("GET"))
	assert.Equal(t, "POST", Method("post"))
	assert.Equal(t, "_OTHER", Method("weird"))
	assert.Equal(t, "_OTHER", Method(""))

	m, o := methodAttrs("GET")
	assert.Equal(t, attribute.String("http.request.method", "GET"), m)
	assert.Equal(t, attribute.KeyValue{}, o)

	m, o = methodAttrs("")
	assert.Equal(t, attribute.String("http.request.method", "_OTHER"), m)
	assert.Equal(t, attribute.KeyValue{}, o)

	m, o = methodAttrs("weird")
	assert.Equal(t, attribute.String("http.request.method", "_OTHER"), m)
	assert.Equal(t, attribute.String("http.request.method_original", "weird"), o)

	m, o = methodAttrs("post")
	assert.Equal(t, attribute.String("http.request.method", "POST"), m)
	assert.Equal(t, attribute.String("http.request.method_original", "post"), o)
}

func TestScheme(t *testing.T) {
	assert.Equal(t, "https", scheme(true))
	assert.Equal(t, "http", scheme(false))
}

func TestIsErrorStatusCode(t *testing.T) {
	assert.True(t, isErrorStatusCode(0))
	assert.True(t, isErrorStatusCode(99))
	assert.False(t, isErrorStatusCode(100))
	assert.False(t, isErrorStatusCode(200))
	assert.False(t, isErrorStatusCode(399))
	assert.True(t, isErrorStatusCode(400))
	assert.True(t, isErrorStatusCode(599))
}

func TestClientResponseAttrsZeroStatus(t *testing.T) {
	// a synthesized response (mock/cache tripper) with no status must not be
	// marked as an error of type "0"
	assert.Empty(t, ClientResponseAttrs(&http.Response{}))
}

func TestClientRequestAttrsHostFallback(t *testing.T) {
	// Go never stores the Host header in req.Header — the fallback must read
	// req.Host
	req := &http.Request{
		Method: http.MethodGet,
		Host:   "fallback.example.com:8080",
		URL:    &url.URL{Scheme: "http", Path: "/resource"},
		Proto:  "HTTP/1.1",
	}

	attrs := ClientRequestAttrs(req)
	assert.Contains(t, attrs, attribute.String("server.address", "fallback.example.com"))
	assert.Contains(t, attrs, attribute.Int("server.port", 8080))
}
