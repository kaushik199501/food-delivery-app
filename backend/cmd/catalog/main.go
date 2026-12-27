// Command catalog runs the catalog service: restaurant discovery and menus.
package main

import (
	"context"
	"log/slog"
	"net/http"
	"os"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/kaushik199501/food-delivery-app/backend/internal/catalog"
	"github.com/kaushik199501/food-delivery-app/backend/internal/catalog/catalogdb"
	"github.com/kaushik199501/food-delivery-app/backend/internal/platform/auth"
	"github.com/kaushik199501/food-delivery-app/backend/internal/platform/cache"
	"github.com/kaushik199501/food-delivery-app/backend/internal/platform/config"
	"github.com/kaushik199501/food-delivery-app/backend/internal/platform/db"
	"github.com/kaushik199501/food-delivery-app/backend/internal/platform/httpx"
	"github.com/kaushik199501/food-delivery-app/backend/internal/platform/observability"
)

const service = "catalog"

func main() {
	log := observability.Logger(service)
	if err := run(context.Background(), log); err != nil {
		log.Error("exit", "err", err)
		os.Exit(1)
	}
}

func run(ctx context.Context, log *slog.Logger) error {
	flush, err := observability.InitSentry(config.Env("SENTRY_DSN", ""), config.Env("APP_ENV", "dev"), service)
	if err != nil {
		return err
	}
	defer flush()

	dbURL, err := config.MustEnv("DATABASE_URL")
	if err != nil {
		return err
	}
	pool, err := db.Open(ctx, dbURL)
	if err != nil {
		return err
	}
	defer pool.Close()

	var c cache.Cache
	if url := config.Env("REDIS_URL", ""); url != "" {
		rc, err := cache.NewRedis(ctx, url)
		if err != nil {
			return err
		}
		defer rc.Client.Close()
		c = rc
	} else {
		log.Warn("REDIS_URL not set; using in-process cache")
		c = cache.NewMemory()
	}

	svc := catalog.NewService(catalogdb.New(pool), c, config.Duration("CATALOG_MENU_TTL", 5*time.Minute), log)

	r := httpx.NewRouter(log)
	r.Get("/healthz", func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusOK) })
	r.Get("/readyz", func(w http.ResponseWriter, r *http.Request) {
		if err := pool.Ping(r.Context()); err != nil {
			httpx.Fail(w, http.StatusServiceUnavailable, "not_ready", "database unreachable")
			return
		}
		w.WriteHeader(http.StatusOK)
	})
	pubKey, err := config.MustEnv("AUTH_JWT_PUBLIC_KEY")
	if err != nil {
		return err
	}
	verifier, err := auth.NewVerifier(pubKey)
	if err != nil {
		return err
	}
	h := catalog.NewHandler(svc, verifier, log)
	h.Routes(r)
	r.Group(func(r chi.Router) {
		r.Use(auth.InternalOnly(config.Env("INTERNAL_API_KEY", "")))
		h.InternalRoutes(r)
	})

	return httpx.Serve(ctx, log, config.Env("CATALOG_HTTP_ADDR", ":8081"), r)
}
