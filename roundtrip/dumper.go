package roundtrip

import (
	"fmt"
	"log/slog"
	"net/http"
	"time"

	"github.com/go-artel/httpx"
	"github.com/go-artel/slogx"
)

// Dumper function wraps an existing http.RoundTripper and dump the request and response to logger.
// maxBodySize is the maximum size of the body to dump. If maxBodySize is 0, no dump is performed.
// If maxBodySize is -1, the entire body is dumped. If maxBodySize is greater than 0, the body is truncated
// to maxBodySize bytes before being dumped.
func Dumper(maxBodySize int, log *slog.Logger) func(http.RoundTripper) http.RoundTripper {
	return func(next http.RoundTripper) http.RoundTripper {
		return Wrap(next, RequestDumper(maxBodySize, log), ResponseDumper(maxBodySize, log))
	}
}

// RequestDumper function wraps an existing http.RoundTripper and dump the request to logger.
// maxBodySize is the maximum size of the body to dump. If maxBodySize is 0, no dump is performed.
// If maxBodySize is -1, the entire body is dumped. If maxBodySize is greater than 0, the body is truncated
// to maxBodySize bytes before being dumped.
func RequestDumper(maxBodySize int, log *slog.Logger) func(http.RoundTripper) http.RoundTripper {
	return func(next http.RoundTripper) http.RoundTripper {
		fn := func(req *http.Request) (*http.Response, error) {
			ctx := req.Context()

			dump, err := httpx.DumpRequest(req, maxBodySize)
			if err != nil {
				log.LogAttrs(
					ctx, slog.LevelWarn,
					"Failed to dump request",
					slog.String("url", req.URL.String()),
					slog.String("from", req.RemoteAddr),
					slog.String("request", string(dump)),
					slogx.Error(err),
				)

				return nil, fmt.Errorf("failed to dump request: %w", err)
			}

			ctx = slogx.ContextWithAttrs(ctx, slog.String("request_dump", string(dump)))
			log.LogAttrs(ctx, slog.LevelDebug, "Sending HTTP request", slog.String("request_dump", string(dump)))

			return next.RoundTrip(req.WithContext(ctx))
		}

		return Func(fn)
	}
}

// ResponseDumper function wraps an existing http.RoundTripper and dump the response to logger.
// maxBodySize is the maximum size of the body to dump. If maxBodySize is 0, no dump is performed.
// If maxBodySize is -1, the entire body is dumped. If maxBodySize is greater than 0, the body is truncated
// to maxBodySize bytes before being dumped.
func ResponseDumper(maxBodySize int, log *slog.Logger) func(http.RoundTripper) http.RoundTripper {
	return func(next http.RoundTripper) http.RoundTripper {
		fn := func(req *http.Request) (*http.Response, error) {
			ctx := req.Context()

			start := time.Now()

			resp, err := next.RoundTrip(req)
			if err != nil {
				log.LogAttrs(ctx, slog.LevelWarn, "Request failed", slogx.Error(err))
				return resp, err
			}

			// determine log level
			// by default, log level is debug
			// if status code is >=4xx, log level is warn
			logLevel := slog.LevelDebug
			if resp.StatusCode >= 400 {
				logLevel = slog.LevelWarn
			}

			// skip additional processing if log level is not enabled
			if !log.Enabled(ctx, logLevel) {
				return resp, nil
			}

			maxSize := maxBodySize
			if httpx.IsUpgradeRequest(req) {
				// if request is an upgrade request, we should not dump the body
				// because it can be a stream of data
				maxSize = 0
			}

			dump, err := httpx.DumpResponse(resp, maxSize)
			if err != nil {
				log.LogAttrs(
					ctx, slog.LevelWarn,
					"Failed to dump response",
					slog.String("url", req.URL.String()),
					slog.String("from", req.RemoteAddr),
					slog.String("response", string(dump)),
					slogx.Error(err),
				)

				return nil, fmt.Errorf("failed to dump response: %w", err)
			}

			log.LogAttrs(
				ctx, logLevel, "Received HTTP response",
				slog.Duration("duration", time.Since(start)),
				slog.String("response_dump", string(dump)),
			)

			return resp, nil
		}

		return Func(fn)
	}
}
