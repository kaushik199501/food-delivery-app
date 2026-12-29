// Command ledger runs the ledger service: it books every order's money as
// double-entry postings and serves balances.
package main

import (
	"context"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/twmb/franz-go/pkg/kgo"

	"github.com/kaushik199501/food-delivery-app/backend/internal/ledger"
	"github.com/kaushik199501/food-delivery-app/backend/internal/platform/audit"
	"github.com/kaushik199501/food-delivery-app/backend/internal/platform/auth"
	"github.com/kaushik199501/food-delivery-app/backend/internal/platform/config"
	"github.com/kaushik199501/food-delivery-app/backend/internal/platform/db"
	"github.com/kaushik199501/food-delivery-app/backend/internal/platform/events"
	"github.com/kaushik199501/food-delivery-app/backend/internal/platform/httpx"
	"github.com/kaushik199501/food-delivery-app/backend/internal/platform/observability"
	"github.com/kaushik199501/food-delivery-app/backend/internal/platform/privacy"
)

const service = "ledger"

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
	// Metrics on METRICS_ADDR for Prometheus (#31); never public.
	observability.ServeMetrics(ctx, config.Env("METRICS_ADDR", ""), log)
	observability.DBGauge(pool, "ledger_rejected_events", "Events the ledger could not book (need a person)",
		`SELECT count(*) FROM ledger.rejected_events`, log)
	verifier.Audit = audit.New(pool, "ledger", log) // every staff change (#30)

	trips := &ledger.HTTPTrips{BaseURL: config.Env("DISPATCH_INTERNAL_URL", "http://localhost:8084"), InternalKey: config.Env("INTERNAL_API_KEY", "")}
	svc := ledger.NewService(pool, trips, ledger.DefaultRules(), log)
	// Settlements (#25): billing details and contract commission from catalog;
	// payouts go through the simulated bank until a payout provider is chosen.
	svc.SetSettlements(&ledger.HTTPRestaurants{BaseURL: config.Env("CATALOG_INTERNAL_URL", "http://localhost:8081"), InternalKey: config.Env("INTERNAL_API_KEY", "")}, nil)
	svc.SetRiders(&ledger.HTTPRiders{BaseURL: config.Env("DISPATCH_INTERNAL_URL", "http://localhost:8084"), InternalKey: config.Env("INTERNAL_API_KEY", "")}) // #52
	go svc.RunScheduler(ctx)
	go svc.RunRiderPay(ctx, 5*time.Minute)
	go svc.RunAdBilling(ctx, &ledger.HTTPAds{BaseURL: config.Env("CATALOG_INTERNAL_URL", "http://localhost:8081"), InternalKey: config.Env("INTERNAL_API_KEY", "")}) // #46
	go privacy.RunErasures(ctx, pool, "ledger", 15*time.Second, svc.Erase, log)                                                                                      // wallet balances given up (#31)

	consumer, err := events.NewConsumer(config.Env("KAFKA_BROKERS", "localhost:9092"), "ledger", "order.placed", "order.status_changed", ledger.TopicRiderMoney, ledger.TopicTicket, ledger.TopicTip, ledger.TopicPurchase)
	if err != nil {
		return err
	}
	defer consumer.Close()
	go func() {
		// Money must not be skipped: an outage stops the consumer and the
		// service exits, so the event is retried after restart. Bad events
		// are parked in ledger.rejected_events instead (see HandleMessage).
		err := events.Consume(ctx, consumer, func(ctx context.Context, r *kgo.Record) error {
			return svc.HandleMessage(ctx, r.Topic, r.Value)
		})
		if err != nil {
			log.Error("ledger: consumer stopped", "err", err)
			stop()
		}
	}()

	r := httpx.NewRouter(log)
	r.Get("/healthz", func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusOK) })
	r.Get("/readyz", func(w http.ResponseWriter, r *http.Request) {
		if pool.Ping(r.Context()) != nil {
			httpx.Fail(w, http.StatusServiceUnavailable, "not_ready", "database unreachable")
			return
		}
		w.WriteHeader(http.StatusOK)
	})
	ledger.NewHandler(svc, verifier, log).Routes(r)
	return httpx.Serve(ctx, log, config.Env("LEDGER_HTTP_ADDR", ":8086"), r)
}
