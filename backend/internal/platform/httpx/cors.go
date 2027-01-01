package httpx

import (
	"net/http"
	"os"
	"strings"
)

// CORS lets the web apps (restaurant dashboard, admin) call the APIs from
// their own origin. Only the exact origins listed are allowed; requests carry
// a bearer token, never cookies, so credentials stay off. An empty list adds
// no headers at all, which is what the mobile apps and server-to-server calls
// need.
func CORS(origins []string) func(http.Handler) http.Handler {
	allowed := make(map[string]bool, len(origins))
	for _, o := range origins {
		if o = strings.TrimRight(strings.TrimSpace(o), "/"); o != "" {
			allowed[o] = true
		}
	}
	return func(next http.Handler) http.Handler {
		if len(allowed) == 0 {
			return next
		}
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			origin := r.Header.Get("Origin")
			if origin == "" {
				next.ServeHTTP(w, r)
				return
			}
			w.Header().Add("Vary", "Origin")
			if !allowed[origin] {
				next.ServeHTTP(w, r)
				return
			}
			h := w.Header()
			h.Set("Access-Control-Allow-Origin", origin)
			if r.Method == http.MethodOptions && r.Header.Get("Access-Control-Request-Method") != "" {
				h.Add("Vary", "Access-Control-Request-Method")
				h.Add("Vary", "Access-Control-Request-Headers")
				h.Set("Access-Control-Allow-Methods", "GET, POST, PUT, PATCH, DELETE")
				h.Set("Access-Control-Allow-Headers", "Authorization, Content-Type, Idempotency-Key, X-Device-ID")
				h.Set("Access-Control-Max-Age", "600")
				w.WriteHeader(http.StatusNoContent)
				return
			}
			next.ServeHTTP(w, r)
		})
	}
}

// corsFromEnv reads CORS_ORIGINS, a comma-separated list such as
// "http://localhost:3000,http://localhost:3001".
func corsFromEnv() []string {
	v := os.Getenv("CORS_ORIGINS")
	if v == "" {
		return nil
	}
	return strings.Split(v, ",")
}
