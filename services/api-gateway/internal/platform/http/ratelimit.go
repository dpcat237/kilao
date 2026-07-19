package http

import (
	"net/http"

	"golang.org/x/time/rate"
)

// RateLimit wraps next in a single global token-bucket limiter (rps requests per
// second, bursting up to burst). When the bucket is empty it rejects the request
// with 429 Too Many Requests and a safe body; otherwise it calls next.
//
// The liveness/readiness probe paths (/healthz, /readyz) are always exempt so a
// request flood can never throttle Kubernetes probes and evict the pod.
func RateLimit(next http.Handler, rps float64, burst int) http.Handler {
	limiter := rate.NewLimiter(rate.Limit(rps), burst)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/healthz", "/readyz":
			next.ServeHTTP(w, r)
			return
		}
		if !limiter.Allow() {
			w.WriteHeader(http.StatusTooManyRequests)
			_, _ = w.Write([]byte("rate limit exceeded"))
			return
		}
		next.ServeHTTP(w, r)
	})
}
