package middleware

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"
	"time"

	"github.com/go-artel/httpx"
	"github.com/gorilla/websocket"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.opentelemetry.io/otel/attribute"
	sdkmetric "go.opentelemetry.io/otel/sdk/metric"
	"go.opentelemetry.io/otel/sdk/metric/metricdata"
	"go.opentelemetry.io/otel/sdk/metric/metricdata/metricdatatest"
)

func TestMeter(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 1*time.Second)
	defer cancel()

	rdr := sdkmetric.NewManualReader()
	defer rdr.Shutdown(ctx)

	mt := sdkmetric.NewMeterProvider(sdkmetric.WithReader(rdr))
	defer mt.Shutdown(ctx)

	regularEntered := make(chan struct{}, 16)
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if httpx.IsUpgradeRequest(r) {
			c, wsErr := (&websocket.Upgrader{}).Upgrade(w, r, nil)
			assert.NoError(t, wsErr)
			defer c.Close()

			time.Sleep(70 * time.Millisecond)

			for range 3 {
				mt, message, readErr := c.ReadMessage()
				if readErr != nil {
					break
				}
				assert.NoError(t, c.WriteMessage(mt, message))
			}
		} else {
			regularEntered <- struct{}{}
			time.Sleep(70 * time.Millisecond)
			w.WriteHeader(http.StatusOK)
			_, err := w.Write([]byte("regular request"))
			assert.NoError(t, err)
		}
	})

	ts := httptest.NewServer(Meter(mt, "handler_name")(handler))

	defer ts.Close()

	t.Run("checks metrics", func(t *testing.T) {
		clientDone := make(chan struct{})
		go func() {
			defer close(clientDone)

			resp, err := http.Get(ts.URL)
			if !assert.NoError(t, err) {
				return
			}

			assert.Equal(t, http.StatusOK, resp.StatusCode)
			assert.NoError(t, resp.Body.Close())
		}()

		// the request is in-flight inside the handler once it signals
		<-regularEntered

		{ // Check inflight metric
			rm := metricdata.ResourceMetrics{}
			require.NoError(t, rdr.Collect(t.Context(), &rm))

			require.Len(t, rm.ScopeMetrics, 1)
			sm := rm.ScopeMetrics[0]
			require.Equal(t, "github.com/go-artel/httpx/middleware", sm.Scope.Name)
			require.Len(t, sm.Metrics, 1)

			exp := metricdata.Metrics{
				Name:        "http_requests_inflight",
				Description: "The number of inflight requests being handled at the same time.",
				Data: metricdata.Sum[int64]{
					DataPoints: []metricdata.DataPoint[int64]{
						{
							Attributes: attribute.NewSet(attribute.String("handler", "handler_name")),
							Value:      1,
						},
					},
					Temporality: metricdata.CumulativeTemporality,
				},
			}
			metricdatatest.AssertEqual(t, exp, sm.Metrics[0], metricdatatest.IgnoreTimestamp())
		}

		// the metrics are recorded before the client receives the response
		<-clientDone

		{ // Now the request has been handled, and the inflight requests gauge should be back to 0
			rm := metricdata.ResourceMetrics{}
			require.NoError(t, rdr.Collect(t.Context(), &rm))

			require.Len(t, rm.ScopeMetrics, 1)
			sm := rm.ScopeMetrics[0]
			require.Equal(t, "github.com/go-artel/httpx/middleware", sm.Scope.Name)
			require.Len(t, sm.Metrics, 2) // 1 - is inflight metric, 2 - is duration histogram

			exp := metricdata.Metrics{
				Name:        "http_requests_inflight",
				Description: "The number of inflight requests being handled at the same time.",
				Data: metricdata.Sum[int64]{
					DataPoints: []metricdata.DataPoint[int64]{
						{
							Attributes: attribute.NewSet(attribute.String("handler", "handler_name")),
							Value:      0,
						},
					},
					Temporality: metricdata.CumulativeTemporality,
				},
			}
			metricdatatest.AssertEqual(t, exp, sm.Metrics[0], metricdatatest.IgnoreTimestamp())
		}

		{ // Check duration histogram
			rm := metricdata.ResourceMetrics{}
			require.NoError(t, rdr.Collect(t.Context(), &rm))

			require.Len(t, rm.ScopeMetrics, 1)
			sm := rm.ScopeMetrics[0]
			require.Equal(t, "github.com/go-artel/httpx/middleware", sm.Scope.Name)
			require.Len(t, sm.Metrics, 2) // 1 - is inflight metric, 2 - is duration histogram

			actData := sm.Metrics[1].Data.(metricdata.Histogram[float64])

			exp := metricdata.Metrics{
				Unit:        "s",
				Name:        "http_request_duration",
				Description: "The latency of the HTTP requests.",
				Data: metricdata.Histogram[float64]{
					DataPoints: []metricdata.HistogramDataPoint[float64]{
						{
							Attributes: attribute.NewSet(
								attribute.String("handler", "handler_name"),
								attribute.String("code", "200"),
								attribute.String("method", "GET"),
							),
							Count:        1,
							Bounds:       []float64{.005, .01, .025, .05, .1, .25, .5, 1, 2.5, 5, 10},
							BucketCounts: actData.DataPoints[0].BucketCounts, // the exact bucket depends on timing
							Min:          actData.DataPoints[0].Min,          // can't predict this
							Max:          actData.DataPoints[0].Max,          // can't predict this
							Sum:          actData.DataPoints[0].Sum,          // can't predict this
						},
					},
					Temporality: metricdata.CumulativeTemporality,
				},
			}
			metricdatatest.AssertEqual(t, exp, sm.Metrics[1], metricdatatest.IgnoreTimestamp(), metricdatatest.IgnoreExemplars())
		}
	})

	t.Run("checks metrics for the request with canceled context", func(t *testing.T) {
		reqCtx, reqCancel := context.WithCancel(ctx)
		defer reqCancel()

		go func() {
			req, err := http.NewRequestWithContext(reqCtx, http.MethodGet, ts.URL, http.NoBody)
			assert.NoError(t, err)
			_, err = http.DefaultClient.Do(req)
			assert.ErrorIs(t, err, context.Canceled)
		}()

		time.Sleep(40 * time.Millisecond)

		{ // Check inflight metric
			rm := metricdata.ResourceMetrics{}
			require.NoError(t, rdr.Collect(ctx, &rm))

			require.Len(t, rm.ScopeMetrics, 1)
			sm := rm.ScopeMetrics[0]
			require.Equal(t, "github.com/go-artel/httpx/middleware", sm.Scope.Name)
			require.Len(t, sm.Metrics, 2) // 1 - is inflight metric, 2 - is duration histogram

			exp := metricdata.Metrics{
				Name:        "http_requests_inflight",
				Description: "The number of inflight requests being handled at the same time.",
				Data: metricdata.Sum[int64]{
					DataPoints: []metricdata.DataPoint[int64]{
						{
							Attributes: attribute.NewSet(attribute.String("handler", "handler_name")),
							Value:      1,
						},
					},
					Temporality: metricdata.CumulativeTemporality,
				},
			}
			metricdatatest.AssertEqual(t, exp, sm.Metrics[0], metricdatatest.IgnoreTimestamp())
		}

		// cancel the request and wait a bit to ensure the handler has time to execute
		reqCancel()

		time.Sleep(50 * time.Millisecond)

		{ // Check inflight metric
			rm := metricdata.ResourceMetrics{}
			require.NoError(t, rdr.Collect(t.Context(), &rm))

			require.Len(t, rm.ScopeMetrics, 1)
			sm := rm.ScopeMetrics[0]
			require.Equal(t, "github.com/go-artel/httpx/middleware", sm.Scope.Name)
			require.Len(t, sm.Metrics, 2) // 1 - is inflight metric, 2 - is duration histogram

			exp := metricdata.Metrics{
				Name:        "http_requests_inflight",
				Description: "The number of inflight requests being handled at the same time.",
				Data: metricdata.Sum[int64]{
					DataPoints: []metricdata.DataPoint[int64]{
						{
							Attributes: attribute.NewSet(attribute.String("handler", "handler_name")),
							Value:      0,
						},
					},
					Temporality: metricdata.CumulativeTemporality,
				},
			}
			metricdatatest.AssertEqual(t, exp, sm.Metrics[0], metricdatatest.IgnoreTimestamp())
		}
	})

	t.Run("checks http connection upgrade inflight requests", func(t *testing.T) {
		wsDone := make(chan bool)
		go func() {
			defer close(wsDone)

			tsURL, err := url.Parse(ts.URL)
			assert.NoError(t, err)
			tsURL.Scheme = "ws"

			ws, _, err := websocket.DefaultDialer.DialContext(ctx, tsURL.String(), nil)
			assert.NoError(t, err)
			defer ws.Close()

			for i := range 3 {
				msg := fmt.Sprintf("message_%d", i)
				assert.NoError(t, ws.WriteMessage(websocket.TextMessage, []byte(msg)))
				_, p, err := ws.ReadMessage()
				assert.NoError(t, err)
				assert.Equal(t, msg, string(p))
			}
		}()

		time.Sleep(40 * time.Millisecond)

		{ // Check connection upgrade inflight metric
			rm := metricdata.ResourceMetrics{}
			require.NoError(t, rdr.Collect(t.Context(), &rm))

			require.Len(t, rm.ScopeMetrics, 1)
			sm := rm.ScopeMetrics[0]
			require.Equal(t, "github.com/go-artel/httpx/middleware", sm.Scope.Name)

			// Find the connection upgrade inflight metric
			var connectionUpgradeMetric *metricdata.Metrics
			for i := range sm.Metrics {
				if sm.Metrics[i].Name == "http_connection_upgrades_requests_inflight" {
					connectionUpgradeMetric = &sm.Metrics[i]
					break
				}
			}

			require.NotNil(t, connectionUpgradeMetric, "connection upgrade inflight metric not found")

			exp := metricdata.Metrics{
				Name:        "http_connection_upgrades_requests_inflight",
				Description: "The number of inflight connection upgrade requests being handled at the same time.",
				Data: metricdata.Sum[int64]{
					DataPoints: []metricdata.DataPoint[int64]{
						{
							Attributes: attribute.NewSet(attribute.String("handler", "handler_name")),
							Value:      1,
						},
					},
					Temporality: metricdata.CumulativeTemporality,
				},
			}
			metricdatatest.AssertEqual(t, exp, *connectionUpgradeMetric, metricdatatest.IgnoreTimestamp())
		}

		<-wsDone

		// Wait a bit more to ensure metrics are updated
		time.Sleep(50 * time.Millisecond)

		{ // Check that connection upgrade inflight metric is back to 0 and duration histogram is recorded
			rm := metricdata.ResourceMetrics{}
			require.NoError(t, rdr.Collect(t.Context(), &rm))

			require.Len(t, rm.ScopeMetrics, 1)
			sm := rm.ScopeMetrics[0]
			require.Equal(t, "github.com/go-artel/httpx/middleware", sm.Scope.Name)

			// Find the connection upgrade inflight metric
			var connectionUpgradeMetric *metricdata.Metrics
			var connectionUpgradeDurationMetric *metricdata.Metrics
			for i := range sm.Metrics {
				switch sm.Metrics[i].Name {
				case "http_connection_upgrades_requests_inflight":
					connectionUpgradeMetric = &sm.Metrics[i]
				case "http_connection_upgrade_request_duration":
					connectionUpgradeDurationMetric = &sm.Metrics[i]
				}
			}

			require.NotNil(t, connectionUpgradeMetric, "connection upgrade inflight metric not found")
			require.NotNil(t, connectionUpgradeDurationMetric, "connection upgrade duration metric not found")

			exp := metricdata.Metrics{
				Name:        "http_connection_upgrades_requests_inflight",
				Description: "The number of inflight connection upgrade requests being handled at the same time.",
				Data: metricdata.Sum[int64]{
					DataPoints: []metricdata.DataPoint[int64]{
						{
							Attributes: attribute.NewSet(attribute.String("handler", "handler_name")),
							Value:      0,
						},
					},
					Temporality: metricdata.CumulativeTemporality,
				},
			}
			metricdatatest.AssertEqual(t, exp, *connectionUpgradeMetric, metricdatatest.IgnoreTimestamp())

			// Check connection upgrade duration histogram
			actData := connectionUpgradeDurationMetric.Data.(metricdata.Histogram[float64])
			expDuration := metricdata.Metrics{
				Unit:        "s",
				Name:        "http_connection_upgrade_request_duration",
				Description: "The latency of the HTTP connection upgrade requests.",
				Data: metricdata.Histogram[float64]{
					DataPoints: []metricdata.HistogramDataPoint[float64]{
						{
							Attributes: attribute.NewSet(
								attribute.String("handler", "handler_name"),
								attribute.String("code", "200"),
								attribute.String("method", "GET"),
							),
							Count:        1,
							Bounds:       []float64{1, 5, 10, 30, 60, 300, 600, 1800, 3600, 7200, 14400, 28800, 43200, 86400, 172800, 604800, 2592000},
							BucketCounts: []uint64{0x1, 0x0, 0x0, 0x0, 0x0, 0x0, 0x0, 0x0, 0x0, 0x0, 0x0, 0x0, 0x0, 0x0, 0x0, 0x0, 0x0, 0x0},
							Min:          actData.DataPoints[0].Min, // can't predict this
							Max:          actData.DataPoints[0].Max, // can't predict this
							Sum:          actData.DataPoints[0].Sum, // can't predict this
						},
					},
					Temporality: metricdata.CumulativeTemporality,
				},
			}
			metricdatatest.AssertEqual(t, expDuration, *connectionUpgradeDurationMetric, metricdatatest.IgnoreTimestamp(), metricdatatest.IgnoreExemplars())
		}

		// Also verify that regular HTTP requests don't affect the connection upgrade metric
		go func() {
			resp, err := http.Get(ts.URL)
			assert.NoError(t, err)
			assert.Equal(t, http.StatusOK, resp.StatusCode)
			body, err := io.ReadAll(resp.Body)
			assert.NoError(t, err)
			assert.Equal(t, "regular request", string(body))
			assert.NoError(t, resp.Body.Close())
		}()

		time.Sleep(40 * time.Millisecond)

		{ // Check that regular request uses http_requests_inflight, not connection upgrade metric
			rm := metricdata.ResourceMetrics{}
			require.NoError(t, rdr.Collect(t.Context(), &rm))

			require.Len(t, rm.ScopeMetrics, 1)
			sm := rm.ScopeMetrics[0]

			// Find metrics
			var httpInflightMetric *metricdata.Metrics
			var connectionUpgradeMetric *metricdata.Metrics
			var httpDurationMetric *metricdata.Metrics
			var connectionUpgradeDurationMetric *metricdata.Metrics
			for i := range sm.Metrics {
				switch sm.Metrics[i].Name {
				case "http_requests_inflight":
					httpInflightMetric = &sm.Metrics[i]
				case "http_connection_upgrades_requests_inflight":
					connectionUpgradeMetric = &sm.Metrics[i]
				case "http_request_duration":
					httpDurationMetric = &sm.Metrics[i]
				case "http_connection_upgrade_request_duration":
					connectionUpgradeDurationMetric = &sm.Metrics[i]
				}
			}

			require.NotNil(t, httpInflightMetric, "http inflight metric not found")
			require.NotNil(t, httpDurationMetric, "http duration metric not found")

			// Regular HTTP request should be counted in http_requests_inflight
			httpData := httpInflightMetric.Data.(metricdata.Sum[int64])
			assert.Equal(t, int64(1), httpData.DataPoints[0].Value, "regular request should be in http_requests_inflight")

			// Regular HTTP request should have duration recorded in http_request_duration
			httpDurationData := httpDurationMetric.Data.(metricdata.Histogram[float64])
			assert.Positive(t, httpDurationData.DataPoints[0].Count, "regular request duration should be recorded")

			// Connection upgrade metrics should be 0 for regular requests
			if connectionUpgradeMetric != nil {
				upgradeData := connectionUpgradeMetric.Data.(metricdata.Sum[int64])
				assert.Equal(t, int64(0), upgradeData.DataPoints[0].Value, "connection upgrade metric should be 0 for regular requests")
			}
			if connectionUpgradeDurationMetric != nil {
				upgradeDurationData := connectionUpgradeDurationMetric.Data.(metricdata.Histogram[float64])
				// Should still be 1 from the previous websocket test, not incremented by the regular request
				assert.Equal(t, uint64(1), upgradeDurationData.DataPoints[0].Count, "connection upgrade duration should not be incremented for regular requests")
			}
		}
	})
}

func TestMeterNormalizesMethod(t *testing.T) {
	rdr := sdkmetric.NewManualReader()
	mt := sdkmetric.NewMeterProvider(sdkmetric.WithReader(rdr))
	defer mt.Shutdown(t.Context())

	handler := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
	})

	ts := httptest.NewServer(Meter(mt, "handler_name")(handler))
	defer ts.Close()

	for _, method := range []string{"BOGUS", "ANOTHER", "get"} {
		req, err := http.NewRequestWithContext(t.Context(), method, ts.URL, http.NoBody)
		require.NoError(t, err)

		resp, err := ts.Client().Do(req)
		require.NoError(t, err)
		require.NoError(t, resp.Body.Close())
	}

	rm := metricdata.ResourceMetrics{}
	require.NoError(t, rdr.Collect(t.Context(), &rm))
	require.Len(t, rm.ScopeMetrics, 1)

	var methods []string
	for _, m := range rm.ScopeMetrics[0].Metrics {
		hist, ok := m.Data.(metricdata.Histogram[float64])
		if !ok {
			continue
		}
		for _, dp := range hist.DataPoints {
			v, _ := dp.Attributes.Value("method")
			methods = append(methods, v.AsString())
		}
	}

	// invented methods collapse into one series so they cannot exhaust the
	// SDK cardinality limit; the standard one is canonicalised
	assert.ElementsMatch(t, []string{"_OTHER", "GET"}, methods)
}
