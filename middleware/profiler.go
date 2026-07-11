package middleware

import (
	"expvar"
	"net/http"
	"net/http/pprof"
	"strings"
)

// Profiler is a middleware handler that exposes the pprof and expvar endpoints
// with the specified prefix.
//
//	router := chi.NewRouter()
//	router.Use(middleware.Profiler("/debug/pprof"))
//
// If you want to expose the endpoints as http.Handler, you can use the following:
//
//	mux := http.NewServeMux()
//	mux.Handle("/debug/pprof/", middleware.Profiler("/debug/pprof/")(http.NotFoundHandler()))
func Profiler(prefix string) func(next http.Handler) http.Handler {
	prefix = strings.TrimSuffix(prefix, "/")

	return func(next http.Handler) http.Handler {
		fn := func(w http.ResponseWriter, r *http.Request) {
			if !strings.HasPrefix(r.URL.Path, prefix) {
				next.ServeHTTP(w, r)
				return
			}

			switch r.URL.Path {
			case prefix:
				http.Redirect(w, r, prefix+"/", http.StatusMovedPermanently)
			case prefix + "/":
				pprof.Index(w, r)
			case prefix + "/cmdline":
				pprof.Cmdline(w, r)
			case prefix + "/profile":
				pprof.Profile(w, r)
			case prefix + "/symbol":
				pprof.Symbol(w, r)
			case prefix + "/trace":
				pprof.Trace(w, r)
			case prefix + "/goroutine":
				pprof.Handler("goroutine").ServeHTTP(w, r)
			case prefix + "/heap":
				pprof.Handler("heap").ServeHTTP(w, r)
			case prefix + "/threadcreate":
				pprof.Handler("threadcreate").ServeHTTP(w, r)
			case prefix + "/block":
				pprof.Handler("block").ServeHTTP(w, r)
			case prefix + "/mutex":
				pprof.Handler("mutex").ServeHTTP(w, r)
			case prefix + "/allocs":
				pprof.Handler("allocs").ServeHTTP(w, r)
			case prefix + "/vars":
				expvar.Handler().ServeHTTP(w, r)
			default:
				next.ServeHTTP(w, r)
			}
		}

		return http.HandlerFunc(fn)
	}
}
