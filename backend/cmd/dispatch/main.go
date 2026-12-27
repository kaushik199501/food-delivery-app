// Command dispatch runs the dispatch service: rider presence, offers and
// first-accept-wins assignment.
package main

import (
	"context"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/twmb/franz-go/pkg/kgo"

	"github.com/kaushik199501/food-delivery-app/backend/internal/dispatch"
	"github.com/kaushik199501/food-delivery-app/backend/internal/platform/auth"
	"github.com/kaushik199501/food-delivery-app/backend/internal/platform/cache"
	"github.com/kaushik199501/food-delivery-app/backend/internal/platform/config"
	"github.com/kaushik199501/food-delivery-app/backend/internal/platform/db"
	"github.com/kaushik199501/food-delivery-app/backend/internal/platform/events"
	"github.com/kaushik199501/food-delivery-app/backend/internal/platform/httpx"
	"github.com/kaushik199501/food-delivery-app/backend/internal/platform/observability"
)

const service = "dispatch"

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
	redisURL, err := config.MustEnv("REDIS_URL")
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
	rc, err := cache.NewRedis(ctx, redisURL)
	if err != nil {
		return err
	}
	defer rc.Client.Close()

	brokers := config.Env("KAFKA_BROKERS", "localhost:9092")
	producer, err := events.NewProducer(brokers)
	if err != nil {
		return err
	}
	defer producer.Close()
	consumer, err := events.NewConsumer(brokers, "dispatch", "order.status_changed")
	if err != nil {
		return err
	}
	defer consumer.Close()

	orders := &dispatch.HTTPOrders{BaseURL: config.Env("ORDERS_INTERNAL_URL", "http://localhost:8083"), InternalKey: config.Env("INTERNAL_API_KEY", "")}
	fleet := dispatch.NewFleet(rc.Client, 60*time.Second)
	svc := dispatch.NewService(pool, fleet, orders, events.Publisher{Client: producer}, dispatch.DefaultRules(), log)

	go svc.RunRounds(ctx, 2*time.Second)
	go func() {
		err := events.Consume(ctx, consumer, func(ctx context.Context, r *kgo.Record) error {
			e, err := dispatch.DecodeOrderEvent(r.Value)
			if err != nil {
				log.Error("dispatch: bad order event, skipped", "offset", r.Offset, "err", err)
				return nil
			}
			return svc.HandleOrderEvent(ctx, e)
		})
		if err != nil {
			log.Error("dispatch: consumer stopped", "err", err)
			stop()
		}
	}()

	r := httpx.NewRouter(log)
	r.Get("/healthz", func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusOK) })
	r.Get("/readyz", func(w http.ResponseWriter, r *http.Request) {
		if pool.Ping(r.Context()) != nil || rc.Client.Ping(r.Context()).Err() != nil {
			httpx.Fail(w, http.StatusServiceUnavailable, "not_ready", "database or redis unreachable")
			return
		}
		w.WriteHeader(http.StatusOK)
	})
	h := dispatch.NewHandler(svc, verifier, log)
	h.Routes(r)
	r.Group(func(r chi.Router) {
		r.Use(auth.InternalOnly(config.Env("INTERNAL_API_KEY", "")))
		h.InternalRoutes(r)
	})
	return httpx.Serve(ctx, log, config.Env("DISPATCH_HTTP_ADDR", ":8084"), r)
}
