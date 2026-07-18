package middleware

import (
	"context"
	"math/rand"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestGracefulConnectionUpgraderDoneNotLost(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan struct{}) // unbuffered: the signal must not depend on a parked receiver

	GracefulConnectionUpgrader(ctx, done)
	cancel()

	// give the shutdown goroutine time to fire before anyone listens
	time.Sleep(50 * time.Millisecond)

	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("shutdown signal was lost: done never delivered")
	}
}

func TestGracefulConnectionUpgraderNilDone(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())

	GracefulConnectionUpgrader(ctx, nil)
	cancel()

	// the shutdown goroutine must tolerate a nil done channel; a panic there
	// would crash the whole test binary
	time.Sleep(50 * time.Millisecond)
}

func TestGracefulConnectionUpgraderCancelsInflightUpgrades(t *testing.T) {
	parentCtx, cancelParent := context.WithCancel(t.Context())
	done := make(chan struct{})
	middleware := GracefulConnectionUpgrader(parentCtx, done)

	entered := make(chan struct{})
	handlerCtxDone := make(chan struct{})

	handler := http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		close(entered)
		<-r.Context().Done()
		close(handlerCtxDone)
	})

	req := httptest.NewRequest(http.MethodGet, "/", http.NoBody)
	req.Header.Set("Connection", "Upgrade")
	req.Header.Set("Upgrade", "websocket")

	finished := make(chan struct{})
	go func() {
		middleware(handler).ServeHTTP(httptest.NewRecorder(), req)
		close(finished)
	}()

	<-entered
	cancelParent()

	select {
	case <-handlerCtxDone:
	case <-time.After(2 * time.Second):
		t.Fatal("in-flight upgraded connection was not cancelled on shutdown")
	}

	<-finished

	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("done was not signalled after all connections finished")
	}
}

func TestGracefulConnectionUpgrade(t *testing.T) {
	t.Run("non upgrade request", func(t *testing.T) {
		parentCtx := t.Context()

		done := make(chan struct{}, 1)
		middleware := GracefulConnectionUpgrader(parentCtx, done)

		mockHandler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusOK)
		})

		handler := middleware(mockHandler)

		req := httptest.NewRequest(http.MethodGet, "http://example.com", http.NoBody)
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, req)

		assert.Equal(t, http.StatusOK, w.Code, "Expected non-upgrade requests to be passed through and receive StatusOK")
	})

	t.Run("running upgrade requests and parent context cancellation", func(t *testing.T) { //nolint:lll // Test function
		const numberOfGoroutines = 5

		done := make(chan struct{}, 1)
		parentCtx, cancelParent := context.WithCancel(t.Context())
		middleware := GracefulConnectionUpgrader(parentCtx, done)

		var goroutineCount atomic.Int64
		var completedRequests atomic.Int64

		mockHandler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			goroutineCount.Add(1)
			defer goroutineCount.Add(-1)
			defer completedRequests.Add(1)

			// Simulate work
			n := rand.Intn(4) + 1
			time.Sleep(time.Duration(10*n) * time.Millisecond)

			w.WriteHeader(http.StatusSwitchingProtocols)
		})

		handler := middleware(mockHandler)

		// Start multiple goroutines to simulate concurrent requests
		for range numberOfGoroutines {
			go func() {
				req := httptest.NewRequest(http.MethodGet, "http://example.com", http.NoBody)
				req.Header.Set("Upgrade", "websocket")
				req.Header.Set("Connection", "Upgrade")
				w := httptest.NewRecorder()
				handler.ServeHTTP(w, req)

				// The response should be either successful or service unavailable (if shutdown started)
				assert.True(t,
					w.Code == http.StatusSwitchingProtocols || w.Code == http.StatusServiceUnavailable,
					"Expected either StatusSwitchingProtocols or StatusServiceUnavailable, got %d", w.Code)
			}()
		}

		// wait for some goroutines to start
		time.Sleep(30 * time.Millisecond)

		// Cancel the parent context to simulate application shutdown
		cancelParent()

		select {
		case <-done:
			// Verify that all goroutines have finished
			assert.Equal(t, int64(0), goroutineCount.Load(), "Expected no goroutines to be leaked")

			// Some requests should have completed successfully
			completed := completedRequests.Load()
			assert.Positive(t, completed, "Expected at least some requests to complete")
			assert.LessOrEqual(t, completed, int64(numberOfGoroutines), "Completed requests should not exceed total")

		case <-time.After(2 * time.Second):
			require.FailNow(t, "Timeout waiting for the middleware to signal completion")
		}
	})

	t.Run("requests during shutdown are rejected", func(t *testing.T) {
		done := make(chan struct{}, 1)
		parentCtx, cancelParent := context.WithCancel(t.Context())
		middleware := GracefulConnectionUpgrader(parentCtx, done)

		mockHandler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusSwitchingProtocols)
		})

		handler := middleware(mockHandler)

		// Cancel context to trigger shutdown
		cancelParent()

		// Wait a bit for shutdown to start
		time.Sleep(10 * time.Millisecond)

		// Try to make a request after shutdown started
		req := httptest.NewRequest(http.MethodGet, "http://example.com", http.NoBody)
		req.Header.Set("Upgrade", "websocket")
		req.Header.Set("Connection", "Upgrade")
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, req)

		// Should be rejected with service unavailable
		assert.Equal(t, http.StatusServiceUnavailable, w.Code,
			"Expected requests during shutdown to be rejected with StatusServiceUnavailable")

		// Wait for done signal
		select {
		case <-done:
			// Success
		case <-time.After(1 * time.Second):
			require.FailNow(t, "Timeout waiting for shutdown completion")
		}
	})
}
