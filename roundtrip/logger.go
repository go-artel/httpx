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
// maxBodySize controls only the body part of the log: 0 omits the body
// (headers are still logged), -1 logs it in full, a positive value truncates
// the logged body to maxBodySize bytes, and any other negative value behaves
// like 0. At most maxBodySize+1 bytes of the body are read into memory (all of
// it for -1) and the body is restored for the actual exchange.
func Logger(maxBodySize int, log *slog.Logger) func(http.RoundTripper) http.RoundTripper {
	return func(next http.RoundTripper) http.RoundTripper {
		return Wrap(next, RequestLogger(maxBodySize, log), ResponseLogger(maxBodySize, log))
	}
}

// RequestLogger logs in structured format a http.Request including query parameters, headers, and body.
// maxBodySize controls only the body part of the log: 0 omits the body
// (headers are still logged), -1 logs it in full, a positive value truncates
// the logged body to maxBodySize bytes, and any other negative value behaves
// like 0. At most maxBodySize+1 bytes of the body are read into memory (all of
// it for -1) and the body is restored for the actual exchange. With -1 the
// entire request body is buffered in memory before the request is sent; avoid
// it for unbounded upload bodies.
func RequestLogger(maxBodySize int, log *slog.Logger) func(http.RoundTripper) http.RoundTripper {
	return func(next http.RoundTripper) http.RoundTripper {
		fn := func(req *http.Request) (*http.Response, error) {
			ctx := req.Context()

			// according to RoundTripper spec, we shouldn't modify the origin
			// request; the shared body is still consumed, which the spec allows
			req = req.Clone(ctx)

			reqInfo, err := httpx.ExtractRequestInfo(req, maxBodySize)
			if err != nil {
				log.LogAttrs(
					ctx, slog.LevelWarn,
					"Failed to get request info",
					slog.String("url", req.URL.String()),
					slog.String("from", req.RemoteAddr),
					slogx.Error(err),
				)
				closeRequestBody(req)

				return nil, fmt.Errorf("failed to get request info: %w", err)
			}

			ctx = slogx.ContextWithAttrs(ctx, slog.Any("request", reqInfo))
			log.LogAttrs(ctx, slog.LevelDebug, "Sending HTTP request", slog.Any("request", reqInfo))

			return next.RoundTrip(req.WithContext(ctx))
		}

		return Func(fn)
	}
}

// ResponseLogger logs in structured format the response including headers, status code and body.
// maxBodySize controls only the body part of the log: 0 omits the body
// (headers are still logged), -1 logs it in full, a positive value truncates
// the logged body to maxBodySize bytes, and any other negative value behaves
// like 0. At most maxBodySize+1 bytes of the body are read into memory (all of
// it for -1) and the body is restored for the actual exchange.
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

			start := time.Now()

			resp, err := next.RoundTrip(req)
			if err != nil {
				attrs := []slog.Attr{
					slog.Duration("duration", time.Since(start)),
					slogx.Error(err),
				}

				if resp != nil {
					maxSize := effectiveMaxSize(req)

					if respInfo, extractErr := httpx.ExtractResponseInfo(resp, maxSize); extractErr == nil {
						attrs = append(attrs, slog.Any("response", respInfo))
					}
				}

				log.LogAttrs(ctx, slog.LevelWarn, "Request failed", attrs...)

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

			maxSize := effectiveMaxSize(req)

			respInfo, err := httpx.ExtractResponseInfo(resp, maxSize)
			if err != nil {
				log.LogAttrs(
					ctx, slog.LevelWarn,
					"Failed to get response info",
					slog.String("host", req.Host),
					slog.String("url", req.URL.String()),
					slogx.Error(err),
				)
				// the response is abandoned: release its connection
				drainBody(resp.Body)

				return nil, fmt.Errorf("failed to get response info: %w", err)
			}

			log.LogAttrs(
				ctx, logLevel, "Received HTTP response",
				slog.Duration("duration", time.Since(start)),
				slog.Any("response", respInfo),
			)

			return resp, nil
		}

		return Func(fn)
	}
}
