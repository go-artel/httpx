package roundtrip

import (
	"fmt"
	"log/slog"
	"net/http"
	"time"

	"github.com/go-artel/httpx"
	"github.com/go-artel/slogx"
)

// Logger function wraps an existing http.RoundTripper and logs in structured format the request and the response.
// maxBodySize is the maximum size of the body to dump. If maxBodySize is 0, no dump is performed.
// If maxBodySize is -1, the entire body is dumped. If maxBodySize is greater than 0, the body is truncated
// to maxBodySize bytes before being dumped.
func Logger(maxBodySize int, log *slog.Logger) func(http.RoundTripper) http.RoundTripper {
	return func(next http.RoundTripper) http.RoundTripper {
		return Wrap(next, RequestLogger(maxBodySize, log), ResponseLogger(maxBodySize, log))
	}
}

// RequestLogger logs in structured format a http.Request including query parameters, headers, and body.
// maxBodySize is the maximum size of the body to dump. If maxBodySize is 0, no dump is performed.
// If maxBodySize is -1, the entire body is dumped. If maxBodySize is greater than 0, the body is truncated
// to maxBodySize bytes before being dumped.
func RequestLogger(maxBodySize int, log *slog.Logger) func(http.RoundTripper) http.RoundTripper {
	return func(next http.RoundTripper) http.RoundTripper {
		fn := func(req *http.Request) (*http.Response, error) {
			ctx := req.Context()

			reqInfo, err := httpx.ExtractRequestInfo(req, maxBodySize)
			if err != nil {
				slogx.With(log, ctx).LogAttrs(
					ctx, slog.LevelWarn,
					"Failed to get request info",
					slog.String("url", req.URL.String()),
					slog.String("from", req.RemoteAddr),
					slog.Any("error", err),
				)

				return nil, fmt.Errorf("failed to get request info: %w", err)
			}

			ctx = slogx.ContextWithAttrs(ctx, slog.Any("request", reqInfo))
			slogx.With(log, ctx).LogAttrs(ctx, slog.LevelDebug, "Sending HTTP request")

			return next.RoundTrip(req.WithContext(ctx))
		}

		return Func(fn)
	}
}

// ResponseLogger logs in structured format the response including headers, status code and body.
// maxBodySize is the maximum size of the body to dump. If maxBodySize is 0, no dump is performed.
// If maxBodySize is -1, the entire body is dumped. If maxBodySize is greater than 0, the body is truncated
// to maxBodySize bytes before being dumped.
func ResponseLogger(maxBodySize int, log *slog.Logger) func(http.RoundTripper) http.RoundTripper {
	effectiveMaxSize := func(req *http.Request) int {
		if httpx.IsUpgradeRequest(req) {
			return 0
		}

		return maxBodySize
	}

	return func(next http.RoundTripper) http.RoundTripper {
		fn := func(req *http.Request) (*http.Response, error) {
			ctx := req.Context()
			l := slogx.With(log, ctx)

			start := time.Now()

			resp, err := next.RoundTrip(req)
			if err != nil {
				attrs := []slog.Attr{
					slog.Float64("execution_time", time.Since(start).Seconds()),
					slog.Any("error", err),
				}

				if resp != nil {
					maxSize := effectiveMaxSize(req)

					if respInfo, extractErr := httpx.ExtractResponseInfo(resp, maxSize); extractErr == nil {
						attrs = append(attrs, slog.Any("response", respInfo))
					}
				}

				l.LogAttrs(ctx, slog.LevelWarn, "Request failed", attrs...)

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
			if !l.Enabled(ctx, logLevel) {
				return resp, nil
			}

			maxSize := effectiveMaxSize(req)

			respInfo, err := httpx.ExtractResponseInfo(resp, maxSize)
			if err != nil {
				l.LogAttrs(
					ctx, slog.LevelWarn,
					"Failed to get response info",
					slog.String("host", req.Host),
					slog.String("url", req.URL.String()),
					slog.Any("error", err),
				)

				return nil, fmt.Errorf("failed to get response info: %w", err)
			}

			l.LogAttrs(
				ctx, logLevel, "Received HTTP response",
				slog.Float64("execution_time", time.Since(start).Seconds()),
				slog.Any("response", respInfo),
			)

			return resp, nil
		}

		return Func(fn)
	}
}
