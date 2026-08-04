package semconv

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestSplitHostPort(t *testing.T) {
	tests := []struct {
		hostport string
		host     string
		port     int
	}{
		{"", "", -1},
		{":8080", "", 8080},
		{"127.0.0.1", "127.0.0.1", -1},
		{"www.example.com", "www.example.com", -1},
		{"127.0.0.1%25en0", "127.0.0.1%25en0", -1},
		{"[]", "", -1}, // Ensure this doesn't panic.
		{"[fe80::1", "", -1},
		{"[fe80::1]", "fe80::1", -1},
		{"[fe80::1%25en0]", "fe80::1%25en0", -1},
		{"[fe80::1]:8080", "fe80::1", 8080},
		{"[fe80::1]::", "", -1}, // Too many colons.
		{"127.0.0.1:", "127.0.0.1", -1},
		{"127.0.0.1:port", "127.0.0.1", -1},
		{"127.0.0.1:8080", "127.0.0.1", 8080},
		{"www.example.com:8080", "www.example.com", 8080},
		{"127.0.0.1%25en0:8080", "127.0.0.1%25en0", 8080},
	}

	for _, test := range tests {
		h, p := splitHostPort(test.hostport)
		assert.Equal(t, test.host, h, test.hostport)
		assert.Equal(t, test.port, p, test.hostport)
	}
}

func TestRequiredHTTPPort(t *testing.T) {
	tests := []struct {
		https bool
		port  int
		want  int
	}{
		{true, 443, -1},
		{true, 80, 80},
		{true, 8081, 8081},
		{false, 443, 443},
		{false, 80, -1},
		{false, 8080, 8080},
		{false, -1, -1},
	}

	for _, test := range tests {
		got := requiredHTTPPort(test.https, test.port)
		assert.Equalf(t, test.want, got, "https=%v port=%d", test.https, test.port)
	}
}

func TestServerClientIP(t *testing.T) {
	tests := []struct {
		xForwardedFor string
		want          string
	}{
		{"", ""},
		{"127.0.0.1", "127.0.0.1"},
		{"127.0.0.1,127.0.0.5", "127.0.0.1"},
	}

	for _, test := range tests {
		assert.Equal(t, test.want, serverClientIP(test.xForwardedFor), test.xForwardedFor)
	}
}

func TestNetProtocol(t *testing.T) {
	tests := map[string]struct {
		name    string
		version string
	}{
		"HTTP/1.0":        {name: "http", version: "1.0"},
		"HTTP/1.1":        {name: "http", version: "1.1"},
		"HTTP/2":          {name: "http", version: "2"},
		"HTTP/3":          {name: "http", version: "3"},
		"SPDY":            {name: "spdy"},
		"SPDY/2":          {name: "spdy", version: "2"},
		"QUIC":            {name: "quic"},
		"unknown/proto/2": {name: "unknown", version: "proto/2"},
		"other":           {name: "other"},
	}

	for proto, want := range tests {
		name, version := netProtocol(proto)
		assert.Equal(t, want.name, name, proto)
		assert.Equal(t, want.version, version, proto)
	}
}

func TestSplitHostPortBareIPv6(t *testing.T) {
	// middleware.RealIP writes a bare (unbracketed) IPv6 literal into
	// RemoteAddr; it must survive as the host instead of vanishing
	host, port := splitHostPort("2001:db8::1")
	assert.Equal(t, "2001:db8::1", host)
	assert.Equal(t, -1, port)
}

func TestServerClientIPValidates(t *testing.T) {
	assert.Equal(t, "1.2.3.4", serverClientIP("1.2.3.4 , 5.6.7.8"), "the first entry must be trimmed")
	assert.Empty(t, serverClientIP("unknown"), "junk entries must not become client.address")
	assert.Empty(t, serverClientIP("for=1.2.3.4"), "RFC 7239 fragments must not become client.address")
}
