// Command notify runs the notification service (#26): push notifications,
// SMS/WhatsApp/email (simulated until providers are chosen), marketing
// campaigns with unsubscribe links, in-app chat and masked calls.
package main

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/twmb/franz-go/pkg/kgo"

	"github.com/kaushik199501/food-delivery-app/backend/internal/notify"
	"github.com/kaushik199501/food-delivery-app/backend/internal/platform/audit"
	"github.com/kaushik199501/food-delivery-app/backend/internal/platform/auth"
	"github.com/kaushik199501/food-delivery-app/backend/internal/platform/config"
	"github.com/kaushik199501/food-delivery-app/backend/internal/platform/db"
	"github.com/kaushik199501/food-delivery-app/backend/internal/platform/events"
	"github.com/kaushik199501/food-delivery-app/backend/internal/platform/httpx"
	"github.com/kaushik199501/food-delivery-app/backend/internal/platform/observability"
	"github.com/kaushik199501/food-delivery-app/backend/internal/platform/privacy"
)

const service = "notify"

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

	prod := config.Env("APP_ENV", "dev") == "production"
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
	secret := config.Env("NOTIFY_UNSUBSCRIBE_SECRET", "")
	if secret == "" {
		if prod {
			return errors.New("NOTIFY_UNSUBSCRIBE_SECRET is required in production")
		}
		secret = "dev-only-unsubscribe-secret"
	}
	pool, err := db.Open(ctx, dbURL)
	if err != nil {
		return err
	}
	defer pool.Close()
	// Metrics on METRICS_ADDR for Prometheus (#31); never public.
	observability.ServeMetrics(ctx, config.Env("METRICS_ADDR", ""), log)
	verifier.Audit = audit.New(pool, "notify", log) // every staff change (#30)

	// Push: Expo's service when NOTIFY_PUSH=expo, else recorded only.
	var push notify.Pusher = notify.SimPush{}
	if config.Env("NOTIFY_PUSH", "sim") == "expo" {
		push = notify.ExpoPush{AccessToken: config.Env("EXPO_ACCESS_TOKEN", "")}
	} else if prod {
		log.Warn("notify: push notifications are simulated (set NOTIFY_PUSH=expo)")
	}
	contacts := notify.HTTPContacts{BaseURL: config.Env("IDENTITY_INTERNAL_URL", "http://localhost:8082"), InternalKey: config.Env("INTERNAL_API_KEY", "")}

	producer, err := events.NewProducer(config.Env("KAFKA_BROKERS", "localhost:9092"))
	if err != nil {
		return err
	}
	defer producer.Close()
	svc := notify.NewService(pool, push, notify.SimText{}, contacts, events.Publisher{Client: producer}, notify.Config{
		UnsubscribeSecret: []byte(secret),
		PublicURL:         config.Env("NOTIFY_PUBLIC_URL", "http://localhost:8087"),
		MaskedNumber:      config.Env("NOTIFY_MASKED_NUMBER", ""),
	}, log)

	go privacy.RunErasures(ctx, pool, "notify", 15*time.Second, svc.Erase, log) // deleted accounts (#31)

	consumer, err := events.NewConsumer(config.Env("KAFKA_BROKERS", "localhost:9092"), "notify", notify.TopicOrderPlaced, notify.TopicOrderStatusChanged, notify.TopicOffersChanged, notify.TopicTicket, notify.TopicTip, notify.TopicPurchase, notify.TopicShift, notify.TopicLevel)
	if err != nil {
		return err
	}
	defer consumer.Close()
	go func() {
		err := events.Consume(ctx, consumer, func(ctx context.Context, r *kgo.Record) error {
			return svc.HandleMessage(ctx, r.Topic, r.Value)
		})
		if err != nil {
			log.Error("notify: consumer stopped", "err", err)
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
	notify.NewHandler(svc, verifier, log).Routes(r)
	return httpx.Serve(ctx, log, config.Env("NOTIFY_HTTP_ADDR", ":8087"), r)
}
