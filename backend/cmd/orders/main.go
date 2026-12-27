// Command orders runs the order service: quotes, placement and the order lifecycle.
package main

import (
	"context"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"

	"github.com/go-chi/chi/v5"

	"github.com/kaushik199501/food-delivery-app/backend/internal/orders"
	"github.com/kaushik199501/food-delivery-app/backend/internal/platform/auth"
	"github.com/kaushik199501/food-delivery-app/backend/internal/platform/config"
	"github.com/kaushik199501/food-delivery-app/backend/internal/platform/db"
	"github.com/kaushik199501/food-delivery-app/backend/internal/platform/events"
	"github.com/kaushik199501/food-delivery-app/backend/internal/platform/httpx"
	"github.com/kaushik199501/food-delivery-app/backend/internal/platform/observability"
)

const service = "orders"

func main() {
	log := observability.Logger(service)
	if err := run(log); err != nil {
		log.Error("exit", "err", err)
		os.Exit(1)
	}
}

func run(log *slog.Logger) error {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	flush, err := observability.InitSentry(config.Env("SENTRY_DSN", ""), config.Env("APP_ENV", "dev"), service)
	if err != nil {
		return err
	}
	defer flush()

	dbURL, err := config.MustEnv("DATABASE_URL")
	if err != nil {
		return err
	}
	pubKey, err := config.MustEnv("AUTH_JWT_PUBLIC_KEY")
	if err != nil {
		return err
	}
	verifier, err := auth.NewVerifier(pubKey)
	if err != nil {
		return err
	}
	pool, err := db.Open(ctx, dbURL)
	if err != nil {
		return err
	}
	defer pool.Close()

	internalKey := config.Env("INTERNAL_API_KEY", "")
	catalog := &orders.HTTPCatalog{BaseURL: config.Env("CATALOG_INTERNAL_URL", "http://localhost:8081"), InternalKey: internalKey}
	svc := orders.NewService(pool, catalog, orders.DefaultPricing(), log)

	producer, err := events.NewProducer(config.Env("KAFKA_BROKERS", "localhost:9092"))
	if err != nil {
		return err
	}
	defer producer.Close()
	go svc.RunOutbox(ctx, producer)

	r := httpx.NewRouter(log)
	r.Get("/healthz", func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusOK) })
	r.Get("/readyz", func(w http.ResponseWriter, r *http.Request) {
		if pool.Ping(r.Context()) != nil {
			httpx.Fail(w, http.StatusServiceUnavailable, "not_ready", "database unreachable")
			return
		}
		w.WriteHeader(http.StatusOK)
	})
	h := orders.NewHandler(svc, verifier, log)
	h.Routes(r)
	r.Group(func(r chi.Router) {
		r.Use(auth.InternalOnly(internalKey))
		h.InternalRoutes(r)
	})
	return httpx.Serve(ctx, log, config.Env("ORDERS_HTTP_ADDR", ":8083"), r)
}
