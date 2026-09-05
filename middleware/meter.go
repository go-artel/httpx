package middleware

import (
	"context"
	"net/http"
	"strconv"
	"time"

	"github.com/go-artel/httpx"
	"github.com/go-artel/httpx/internal/semconv"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/metric"
)

// Meter is a middleware handler for collecting metrics via the OpenTelemetry SDK.
// It tracks the number of in-flight requests and measures the latency of HTTP requests.
// This function was created for backward compatibility with a previous Prometheus metrics middleware.
// Should there be an error during metric creation, Meter will panic.
func Meter(meterProvider metric.MeterProvider, routeName string) func(http.Handler) http.Handler {
	handlerErr := func(err error) {
		if err != nil {
			// Assuming otel.Handle logs the error or does some other handling.
			otel.Handle(err)
			panic(err)
		}
	}

	meter := meterProvider.Meter(instrumentationName)

	httpInflightCounter, err := meter.Int64UpDownCounter(
		"http_requests_inflight",
		metric.WithDescription("The number of inflight requests being handled at the same time."),
	)
	handlerErr(err)

	connectionUpgradeInflightCounter, err := meter.Int64UpDownCounter(
		"http_connection_upgrades_requests_inflight",
		metric.WithDescription("The number of inflight connection upgrade requests being handled at the same time."),
	)
	handlerErr(err)

	reqDurationHistogram, err := meter.Float64Histogram(
		"http_request_duration",
		metric.WithDescription("The latency of the HTTP requests."),
		metric.WithExplicitBucketBoundaries(.005, .01, .025, .05, .1, .25, .5, 1, 2.5, 5, 10),
		metric.WithUnit("s"),
	)
	handlerErr(err)

	connectionUpgradeDurationHistogram, err := meter.Float64Histogram(
		"http_connection_upgrade_request_duration",
		metric.WithDescription("The latency of the HTTP connection upgrade requests."),
		metric.WithExplicitBucketBoundaries(
			1, 5, 10, 30, 60, // 1-60 sec
			300, 600, 1800, 3600, // 5, 10, 30, 60 min
			7200, 14400, 28800, // 2, 4, 8 hours
			43200, 86400, // 12, 24 hours
			172800, 604800, // 2, 7 days
			2592000, // 30 days
		),
		metric.WithUnit("s"),
	)
	handlerErr(err)

	handlerAttr := attribute.String("handler", routeName)

	recordInflightRequest := func(r *http.Request, counter metric.Int64UpDownCounter) func() {
		counter.Add(r.Context(), 1, metric.WithAttributes(handlerAttr))

		return func() {
			// have to create a new context with timeout because the request context is maybe already canceled
			ctx, cancel := context.WithTimeout(context.Background(), 1*time.Second)
			counter.Add(ctx, -1, metric.WithAttributes(handlerAttr))
			cancel()
		}
	}

	return func(next http.Handler) http.Handler {
		fn := func(w http.ResponseWriter, r *http.Request) {
			isUpgrade := httpx.IsUpgradeRequest(r)

			if isUpgrade {
				defer recordInflightRequest(r, connectionUpgradeInflightCounter)()
			} else {
				defer recordInflightRequest(r, httpInflightCounter)()
			}

			wrw := httpx.NewWrapResponseWriter(w, r.ProtoMajor)
			start := time.Now()

			defer func() {
				// have to create a new context with timeout because the request context is maybe already canceled
				ctx, cancel := context.WithTimeout(context.Background(), 1*time.Second)

				attrs := []attribute.KeyValue{
					handlerAttr,
					attribute.String("method", semconv.Method(r.Method)),
					attribute.String("code", strconv.Itoa(wrw.Status())),
				}

				if isUpgrade {
					connectionUpgradeDurationHistogram.Record(ctx, time.Since(start).Seconds(), metric.WithAttributes(attrs...))
				} else {
					reqDurationHistogram.Record(ctx, time.Since(start).Seconds(), metric.WithAttributes(attrs...))
				}

				cancel()
			}()

			next.ServeHTTP(wrw, r)
		}

		return http.HandlerFunc(fn)
	}
}

// MeterDefault is a middleware handler that collects metrics via OpenTelemetry SDK.
// It's like Meter but uses default meter provider.
func MeterDefault(routeName string) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return Meter(otel.GetMeterProvider(), routeName)(next)
	}
}
