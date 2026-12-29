// Package api holds the OpenAPI specs. This test keeps each spec in step with
// the routes the service actually registers.
package api

import (
	"encoding/base64"
	"io"
	"log/slog"
	"net/http"
	"os"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"
	"go.yaml.in/yaml/v3"

	"github.com/kaushik199501/food-delivery-app/backend/internal/catalog"
	"github.com/kaushik199501/food-delivery-app/backend/internal/dispatch"
	"github.com/kaushik199501/food-delivery-app/backend/internal/identity"
	"github.com/kaushik199501/food-delivery-app/backend/internal/ledger"
	"github.com/kaushik199501/food-delivery-app/backend/internal/notify"
	"github.com/kaushik199501/food-delivery-app/backend/internal/orders"
	"github.com/kaushik199501/food-delivery-app/backend/internal/payments"
	"github.com/kaushik199501/food-delivery-app/backend/internal/platform/auth"
	"github.com/kaushik199501/food-delivery-app/backend/internal/platform/cache"
)

func specRoutes(t *testing.T, file string) []string {
	t.Helper()
	b, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	var doc struct {
		Paths map[string]map[string]any `yaml:"paths"`
	}
	if err := yaml.Unmarshal(b, &doc); err != nil {
		t.Fatal(err)
	}
	var out []string
	for p, ops := range doc.Paths {
		for m := range ops {
			if m == "parameters" || m == "summary" || m == "description" {
				continue // path-level fields, not operations
			}
			out = append(out, strings.ToUpper(m)+" "+p)
		}
	}
	sort.Strings(out)
	return out
}

func routerRoutes(t *testing.T, r chi.Router) []string {
	t.Helper()
	var out []string
	err := chi.Walk(r, func(method, route string, _ http.Handler, _ ...func(http.Handler) http.Handler) error {
		out = append(out, method+" "+strings.TrimSuffix(route, "/"))
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	sort.Strings(out)
	return out
}

func assertSame(t *testing.T, spec, code []string) {
	t.Helper()
	if strings.Join(spec, "\n") != strings.Join(code, "\n") {
		t.Fatalf("spec and router differ\nspec:\n  %s\nrouter:\n  %s", strings.Join(spec, "\n  "), strings.Join(code, "\n  "))
	}
}

var discard = slog.New(slog.NewTextHandler(io.Discard, nil))

func TestCatalogSpecMatchesRoutes(t *testing.T) {
	r := chi.NewRouter()
	signer, _ := auth.NewSigner(base64.StdEncoding.EncodeToString(make([]byte, 32)))
	ch := catalog.NewHandler(catalog.NewService(nil, cache.NewMemory(), time.Minute, discard), signer.Verifier(), discard)
	ch.Routes(r)
	ch.FlagRoutes(r, nil)
	ch.FavouriteRoutes(r, nil)
	ch.AdRoutes(r, nil)
	ch.VisitRoutes(r, nil)
	catalog.NewOnboardingHandler(nil, signer.Verifier(), discard).Routes(r)
	catalog.NewMenuHandler(nil, signer.Verifier(), discard).Routes(r)
	catalog.NewBannerHandler(nil, signer.Verifier(), discard).Routes(r)
	assertSame(t, specRoutes(t, "catalog.yaml"), routerRoutes(t, r))
}

func TestIdentitySpecMatchesRoutes(t *testing.T) {
	r := chi.NewRouter()
	identity.NewHandler(identity.NewTestService(), discard).Routes(r)
	assertSame(t, specRoutes(t, "identity.yaml"), routerRoutes(t, r))
}

func TestOrdersSpecMatchesRoutes(t *testing.T) {
	r := chi.NewRouter()
	signer, _ := auth.NewSigner(base64.StdEncoding.EncodeToString(make([]byte, 32)))
	orders.NewHandler(nil, signer.Verifier(), discard).Routes(r)
	payments.NewHandler(payments.NewService(nil, payments.NewSim(nil, "", "spec"), nil, discard), signer.Verifier(), discard).Routes(r)
	assertSame(t, specRoutes(t, "orders.yaml"), routerRoutes(t, r))
}

func TestDispatchSpecMatchesRoutes(t *testing.T) {
	r := chi.NewRouter()
	signer, _ := auth.NewSigner(base64.StdEncoding.EncodeToString(make([]byte, 32)))
	dispatch.NewHandler(nil, signer.Verifier(), discard).Routes(r)
	assertSame(t, specRoutes(t, "dispatch.yaml"), routerRoutes(t, r))
}

func TestLedgerSpecMatchesRoutes(t *testing.T) {
	r := chi.NewRouter()
	signer, _ := auth.NewSigner(base64.StdEncoding.EncodeToString(make([]byte, 32)))
	ledger.NewHandler(nil, signer.Verifier(), discard).Routes(r)
	assertSame(t, specRoutes(t, "ledger.yaml"), routerRoutes(t, r))
}

func TestNotifySpecMatchesRoutes(t *testing.T) {
	r := chi.NewRouter()
	signer, _ := auth.NewSigner(base64.StdEncoding.EncodeToString(make([]byte, 32)))
	notify.NewHandler(nil, signer.Verifier(), discard).Routes(r)
	assertSame(t, specRoutes(t, "notify.yaml"), routerRoutes(t, r))
}
