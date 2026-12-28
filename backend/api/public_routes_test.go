package api

import (
	"os"
	"regexp"
	"strings"
	"testing"
)

type proxyRoute struct {
	service string
	path    *regexp.Regexp
}

// proxyRoutes reads the "@service path ..." lines of the deployed proxy's
// config in order. In Caddy a "*" matches any characters, slashes included.
func proxyRoutes(t *testing.T) []proxyRoute {
	t.Helper()
	b, err := os.ReadFile("../../deploy/caddy/Caddyfile")
	if err != nil {
		t.Fatal(err)
	}
	var out []proxyRoute
	for line := range strings.Lines(string(b)) {
		f := strings.Fields(line)
		if len(f) < 3 || !strings.HasPrefix(f[0], "@") || f[1] != "path" {
			continue
		}
		for _, p := range f[2:] {
			expr := "^" + strings.ReplaceAll(regexp.QuoteMeta(p), `\*`, ".*") + "$"
			out = append(out, proxyRoute{f[0][1:], regexp.MustCompile(expr)})
		}
	}
	return out
}

func proxied(routes []proxyRoute, path string) string {
	for _, r := range routes {
		if r.path.MatchString(path) {
			return r.service
		}
	}
	return ""
}

func TestProxyReachesEveryPublicEndpoint(t *testing.T) {
	routes := proxyRoutes(t)
	param := regexp.MustCompile(`\{[^}]+\}`)
	for _, service := range []string{"catalog", "identity", "orders", "dispatch", "ledger", "notify"} {
		for _, route := range specRoutes(t, service+".yaml") {
			_, path, _ := strings.Cut(route, " ")
			if got := proxied(routes, param.ReplaceAllString(path, "x")); got != service {
				t.Errorf("%s belongs to %s, but deploy/caddy/Caddyfile sends it to %q", route, service, got)
			}
		}
	}
	for _, path := range []string{"/internal/v1/price-check", "/readyz"} {
		if got := proxied(routes, path); got != "" {
			t.Errorf("%s must not be public, but goes to %s", path, got)
		}
	}
}
