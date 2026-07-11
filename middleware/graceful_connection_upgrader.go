package middleware

import (
	"context"
	"net/http"
	"sync"

	"github.com/go-artel/httpx"
)

// GracefulConnectionUpgrader is a middleware that implements a graceful upgrade for an HTTP handler for upgraded
// connections. When this context is cancelled, the middleware waits for all in-progress requests to finish before
// returning
func GracefulConnectionUpgrader(parentCtx context.Context, done chan<- struct{}) func(http.Handler) http.Handler {
	wg := &sync.WaitGroup{}
	mu := &sync.RWMutex{}
	shuttingDown := false

	context.AfterFunc(parentCtx, func() {
		// Acquire write lock to set shutdown flag and prevent new requests
		mu.Lock()
		shuttingDown = true
		mu.Unlock()

		// Wait for all existing requests to complete
		wg.Wait()

		select {
		case done <- struct{}{}:
		default:
		}
	})

	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if !httpx.IsUpgradeRequest(r) {
				next.ServeHTTP(w, r)
				return
			}

			// Check if we're shutting down with read lock
			mu.RLock()
			if shuttingDown {
				mu.RUnlock()
				// Server is shutting down, reject new upgrade requests
				w.WriteHeader(http.StatusServiceUnavailable)

				return
			}

			// Add to WaitGroup while holding the read lock
			wg.Add(1)
			mu.RUnlock()

			defer wg.Done()

			reqCtx, cancel := context.WithCancel(r.Context())
			defer cancel()

			go func() {
				select {
				// top-level context is done, cancel the upgraded connection handler context
				case <-parentCtx.Done():
					cancel()
					// request already done
				case <-reqCtx.Done():
				}
			}()

			next.ServeHTTP(w, r.WithContext(reqCtx))
		})
	}
}
