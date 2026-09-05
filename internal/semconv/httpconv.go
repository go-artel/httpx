package semconv

import (
	"net/http"
	"strconv"
	"strings"

	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/codes"
	otelsemconv "go.opentelemetry.io/otel/semconv/v1.41.0"
)

// ServerRequestAttrs returns trace attributes for an HTTP request received by a
// server. server.address, http.request.method and url.scheme are always
// returned; server.port, http.request.method.original, network.peer.*,
// user_agent.original, client.address, url.path and network.protocol.* are
// added when the corresponding value is present.
func ServerRequestAttrs(req *http.Request) []attribute.KeyValue {
	host, rawPort := splitHostPort(req.Host)
	hostPort := requiredHTTPPort(req.TLS != nil, rawPort)

	method, methodOriginal := methodAttrs(req.Method)
	peer, peerPort := splitHostPort(req.RemoteAddr)

	// client.address: the X-Forwarded-For client, falling back to the peer.
	clientIP := serverClientIP(req.Header.Get("X-Forwarded-For"))
	if clientIP == "" {
		clientIP = peer
	}

	var path string
	if req.URL != nil {
		path = req.URL.Path
	}

	protoName, protoVersion := netProtocol(req.Proto)

	attrs := make([]attribute.KeyValue, 0, 12)
	attrs = append(
		attrs,
		otelsemconv.ServerAddress(host),
		method,
		otelsemconv.URLScheme(scheme(req.TLS != nil)),
	)

	if hostPort > 0 {
		attrs = append(attrs, otelsemconv.ServerPort(hostPort))
	}

	if methodOriginal != (attribute.KeyValue{}) {
		attrs = append(attrs, methodOriginal)
	}

	if peer != "" {
		attrs = append(attrs, otelsemconv.NetworkPeerAddress(peer))
		if peerPort > 0 {
			attrs = append(attrs, otelsemconv.NetworkPeerPort(peerPort))
		}
	}

	if useragent := req.UserAgent(); useragent != "" {
		attrs = append(attrs, otelsemconv.UserAgentOriginal(useragent))
	}

	if clientIP != "" {
		attrs = append(attrs, otelsemconv.ClientAddress(clientIP))
	}

	if path != "" {
		attrs = append(attrs, otelsemconv.URLPath(path))
	}

	if protoName != "" && protoName != "http" {
		attrs = append(attrs, otelsemconv.NetworkProtocolName(protoName))
	}

	if protoVersion != "" {
		attrs = append(attrs, otelsemconv.NetworkProtocolVersion(protoVersion))
	}

	return attrs
}

// ServerStatus maps an HTTP status code returned by a server to a span status.
// Following the OTel HTTP conventions only 5xx (and out-of-range codes) are
// errors; 4xx is the client's fault and leaves the status unset.
func ServerStatus(code int) (status codes.Code, msg string) {
	if code < 100 || code >= 600 {
		return codes.Error, "Invalid HTTP status code " + strconv.Itoa(code)
	}

	if code >= 500 {
		return codes.Error, ""
	}

	return codes.Unset, ""
}

// ClientRequestAttrs returns trace attributes for an HTTP request made by a
// client. http.request.method, url.full and server.address are always
// returned; http.request.method.original, server.port and network.protocol.*
// are added when the corresponding value is present.
func ClientRequestAttrs(req *http.Request) []attribute.KeyValue {
	var urlHost string
	if req.URL != nil {
		urlHost = req.URL.Host
	}

	// req.Host, not req.Header.Get("Host"): Go never stores the Host header in
	// req.Header, so the latter is always empty
	var host string
	var port int
	for _, hostport := range []string{urlHost, req.Host} {
		host, port = splitHostPort(hostport)
		if host != "" || port > 0 {
			break
		}
	}

	serverPort := requiredHTTPPort(req.URL != nil && req.URL.Scheme == "https", port)
	protoName, protoVersion := netProtocol(req.Proto)
	method, methodOriginal := methodAttrs(req.Method)

	attrs := make([]attribute.KeyValue, 0, 7)
	attrs = append(attrs, method)

	if methodOriginal != (attribute.KeyValue{}) {
		attrs = append(attrs, methodOriginal)
	}

	attrs = append(
		attrs,
		otelsemconv.URLFull(clientURL(req)),
		otelsemconv.ServerAddress(host),
	)

	if serverPort > 0 {
		attrs = append(attrs, otelsemconv.ServerPort(serverPort))
	}

	if protoName != "" && protoName != "http" {
		attrs = append(attrs, otelsemconv.NetworkProtocolName(protoName))
	}

	if protoVersion != "" {
		attrs = append(attrs, otelsemconv.NetworkProtocolVersion(protoVersion))
	}

	return attrs
}

// ClientResponseAttrs returns trace attributes for an HTTP response received by
// a client: http.response.status_code and, for error status codes, error.type.
func ClientResponseAttrs(resp *http.Response) []attribute.KeyValue {
	attrs := make([]attribute.KeyValue, 0, 2)

	if resp.StatusCode > 0 {
		attrs = append(attrs, otelsemconv.HTTPResponseStatusCode(resp.StatusCode))
	}

	// a synthesized response (mock/cache tripper) may carry no status at all;
	// don't mark it as an error of type "0"
	if resp.StatusCode > 0 && isErrorStatusCode(resp.StatusCode) {
		attrs = append(attrs, otelsemconv.ErrorTypeKey.String(strconv.Itoa(resp.StatusCode)))
	}

	return attrs
}

// ClientStatus maps an HTTP status code received by a client to a span status.
// Any 4xx or 5xx (and out-of-range codes) is an error.
func ClientStatus(code int) (status codes.Code, msg string) {
	if code < 100 || code >= 600 {
		return codes.Error, "Invalid HTTP status code " + strconv.Itoa(code)
	}

	if code >= 400 {
		return codes.Error, ""
	}

	return codes.Unset, ""
}

var methodLookup = map[string]attribute.KeyValue{ //nolint:gochecknoglobals // read-only, effectively a constant.
	http.MethodConnect: otelsemconv.HTTPRequestMethodConnect,
	http.MethodDelete:  otelsemconv.HTTPRequestMethodDelete,
	http.MethodGet:     otelsemconv.HTTPRequestMethodGet,
	http.MethodHead:    otelsemconv.HTTPRequestMethodHead,
	http.MethodOptions: otelsemconv.HTTPRequestMethodOptions,
	http.MethodPatch:   otelsemconv.HTTPRequestMethodPatch,
	http.MethodPost:    otelsemconv.HTTPRequestMethodPost,
	http.MethodPut:     otelsemconv.HTTPRequestMethodPut,
	http.MethodTrace:   otelsemconv.HTTPRequestMethodTrace,
}

// Method returns the canonical HTTP request method name for method: the
// upper-case standard method when method is one (case-insensitively), or
// "_OTHER" otherwise, so client-chosen methods cannot inflate cardinality.
func Method(method string) string {
	attr, _ := methodAttrs(method)

	return attr.Value.AsString()
}

// methodAttrs returns the http.request.method attribute for method plus the
// http.request.method.original attribute when method is non-standard (a zero
// KeyValue otherwise).
func methodAttrs(method string) (attr, original attribute.KeyValue) {
	if method == "" {
		return otelsemconv.HTTPRequestMethodOther, attribute.KeyValue{}
	}

	if attr, ok := methodLookup[method]; ok {
		return attr, attribute.KeyValue{}
	}

	orig := otelsemconv.HTTPRequestMethodOriginal(method)
	if attr, ok := methodLookup[strings.ToUpper(method)]; ok {
		return attr, orig
	}

	return otelsemconv.HTTPRequestMethodOther, orig
}

func scheme(https bool) string {
	if https {
		return "https"
	}

	return "http"
}

// clientURL renders req.URL with any userinfo (username/password) stripped.
func clientURL(req *http.Request) string {
	if req.URL == nil {
		return ""
	}

	userinfo := req.URL.User
	req.URL.User = nil
	u := req.URL.String()
	req.URL.User = userinfo

	return u
}

func isErrorStatusCode(code int) bool {
	return code >= 400 || code < 100
}
