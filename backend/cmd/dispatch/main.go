// Command dispatch runs the dispatch service: rider presence, offers and
// first-accept-wins assignment.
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

	"github.com/go-chi/chi/v5"
	"github.com/twmb/franz-go/pkg/kgo"

	"github.com/kaushik199501/food-delivery-app/backend/internal/dispatch"
	"github.com/kaushik199501/food-delivery-app/backend/internal/platform/audit"
	"github.com/kaushik199501/food-delivery-app/backend/internal/platform/auth"
	"github.com/kaushik199501/food-delivery-app/backend/internal/platform/blob"
	"github.com/kaushik199501/food-delivery-app/backend/internal/platform/cache"
	"github.com/kaushik199501/food-delivery-app/backend/internal/platform/config"
	"github.com/kaushik199501/food-delivery-app/backend/internal/platform/db"
	"github.com/kaushik199501/food-delivery-app/backend/internal/platform/events"
	"github.com/kaushik199501/food-delivery-app/backend/internal/platform/httpx"
	"github.com/kaushik199501/food-delivery-app/backend/internal/platform/observability"
	"github.com/kaushik199501/food-delivery-app/backend/internal/platform/people"
	"github.com/kaushik199501/food-delivery-app/backend/internal/platform/privacy"
	"github.com/kaushik199501/food-delivery-app/backend/internal/platform/seal"
)

const (
	service    = "dispatch"
	topicRated = "order.rated" // the customer's stars for the delivery (#51)
)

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
	// Metrics on METRICS_ADDR for Prometheus (#31); never public.
	observability.ServeMetrics(ctx, config.Env("METRICS_ADDR", ""), log)
	observability.DBGauge(pool, "dispatch_trips_waiting_5m", "Trips looking for a rider for over 5 minutes",
		`SELECT count(*) FROM dispatch.jobs WHERE status = 'searching' AND created_at < now() - interval '5 minutes'`, log)
	observability.DBGauge(pool, "dispatch_outbox_unpublished", "Rider money events not yet sent to Kafka",
		`SELECT count(*) FROM dispatch.outbox WHERE published_at IS NULL`, log)
	verifier.Audit = audit.New(pool, "dispatch", log) // every staff change (#30)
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
	consumer, err := events.NewConsumer(brokers, "dispatch", "order.status_changed", topicRated)
	if err != nil {
		return err
	}
	defer consumer.Close()

	orders := &dispatch.HTTPOrders{BaseURL: config.Env("ORDERS_INTERNAL_URL", "http://localhost:8083"), InternalKey: config.Env("INTERNAL_API_KEY", "")}
	fleet := dispatch.NewFleet(rc.Client, 60*time.Second)
	svc := dispatch.NewService(pool, fleet, orders, events.Publisher{Client: producer}, dispatch.DefaultRules(), log)
	svc.SetPeople(&people.HTTP{BaseURL: config.Env("IDENTITY_INTERNAL_URL", "http://localhost:8082"), InternalKey: config.Env("INTERNAL_API_KEY", "")}) // #53

	if err := setupKYC(ctx, svc, log); err != nil {
		return err
	}
	go svc.RunRounds(ctx, 2*time.Second)
	go svc.RunShifts(ctx, time.Minute)
	go svc.RunLevels(ctx, 10*time.Minute)
	go privacy.RunErasures(ctx, pool, "dispatch", 15*time.Second, dispatch.Erase, log) // deleted accounts (#31)
	go svc.RunOutbox(ctx, producer)
	go func() {
		err := events.Consume(ctx, consumer, func(ctx context.Context, r *kgo.Record) error {
			if r.Topic == topicRated {
				return svc.HandleRated(ctx, r.Value)
			}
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

// devKYCKey is used only outside production when KYC_ENCRYPTION_KEY is unset
// (the same development key catalog uses). Never use it for real data.
const devKYCKey = "ZGV2LW9ubHkta3ljLWtleS1kby1ub3QtdXNlLTMyYnk="

// setupKYC gives dispatch the key for rider documents and the private store
// for doorstep photos: the KYC bucket in production, a folder in development.
func setupKYC(ctx context.Context, svc *dispatch.Service, log *slog.Logger) error {
	prod := config.Env("APP_ENV", "dev") == "production"
	key := config.Env("KYC_ENCRYPTION_KEY", "")
	if key == "" {
		if prod {
			return errors.New("KYC_ENCRYPTION_KEY is required in production")
		}
		log.Warn("KYC_ENCRYPTION_KEY not set; using the development key")
		key = devKYCKey
	}
	box, err := seal.New(key)
	if err != nil {
		return err
	}
	var store blob.Store
	if bucket := config.Env("KYC_S3_BUCKET", ""); bucket != "" {
		s3, err := blob.NewS3(ctx, bucket)
		if err != nil {
			return err
		}
		store = s3
	} else {
		if prod {
			return errors.New("KYC_S3_BUCKET is required in production")
		}
		store = blob.Disk{Dir: config.Env("BLOB_DIR", "./data/blobs")}
	}
	// No rider verification provider is chosen yet: checks are simulated.
	log.Warn("rider KYC verification is simulated")
	svc.SetKYC(box, store)
	return nil
}
