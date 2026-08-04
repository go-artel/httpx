package semconv

import (
	"net"
	"strconv"
	"strings"
)

// splitHostPort splits a network address hostport of the form "host",
// "host%zone", "[host]", "[host%zone]", "host:port", "host%zone:port",
// "[host]:port", "[host%zone]:port", or ":port" into host or host%zone and
// port.
//
// An empty host is returned if it is not provided or unparsable. A negative
// port is returned if it is not provided or unparsable.
func splitHostPort(hostport string) (host string, port int) {
	port = -1

	if strings.HasPrefix(hostport, "[") {
		addrEnd := strings.LastIndexByte(hostport, ']')
		if addrEnd < 0 {
			return host, port // Invalid hostport.
		}

		if i := strings.LastIndexByte(hostport[addrEnd:], ':'); i < 0 {
			host = hostport[1:addrEnd]

			return host, port
		}
	} else if i := strings.LastIndexByte(hostport, ':'); i < 0 {
		host = hostport

		return host, port
	}

	host, pStr, err := net.SplitHostPort(hostport)
	if err != nil {
		// a bare (unbracketed) IPv6 literal — e.g. what middleware.RealIP puts
		// into RemoteAddr — fails SplitHostPort but is a valid portless host
		if ip := net.ParseIP(hostport); ip != nil {
			return hostport, port
		}

		return host, port
	}

	p, err := strconv.ParseUint(pStr, 10, 16)
	if err != nil {
		return host, port
	}

	return host, int(p) //nolint:gosec // parsed as uint16, always fits int.
}

// requiredHTTPPort returns port when it must be reported for the given scheme,
// or -1 when it is the scheme's default (80 for http, 443 for https).
func requiredHTTPPort(https bool, port int) int {
	if https {
		if port > 0 && port != 443 {
			return port
		}

		return -1
	}

	if port > 0 && port != 80 {
		return port
	}

	return -1
}

// serverClientIP returns the first address of an X-Forwarded-For header value.
// The entry is trimmed and validated so junk values ("unknown", RFC 7239
// fragments) don't end up as client.address.
func serverClientIP(xForwardedFor string) string {
	if idx := strings.IndexByte(xForwardedFor, ','); idx >= 0 {
		xForwardedFor = xForwardedFor[:idx]
	}

	xForwardedFor = strings.TrimSpace(xForwardedFor)
	if net.ParseIP(xForwardedFor) == nil {
		return ""
	}

	return xForwardedFor
}

// netProtocol splits an HTTP proto string (e.g. "HTTP/1.1") into a normalized
// lowercase protocol name and its version.
func netProtocol(proto string) (name, version string) {
	name, version, _ = strings.Cut(proto, "/")

	switch name {
	case "HTTP":
		name = "http"
	case "QUIC":
		name = "quic"
	case "SPDY":
		name = "spdy"
	default:
		name = strings.ToLower(name)
	}

	return name, version
}
