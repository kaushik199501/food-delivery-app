// Command orders runs the order service: quotes, placement and the order lifecycle.
package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/kaushik199501/food-delivery-app/backend/internal/orders"
	"github.com/kaushik199501/food-delivery-app/backend/internal/payments"
	"github.com/kaushik199501/food-delivery-app/backend/internal/platform/audit"
	"github.com/kaushik199501/food-delivery-app/backend/internal/platform/auth"
	"github.com/kaushik199501/food-delivery-app/backend/internal/platform/blob"
	"github.com/kaushik199501/food-delivery-app/backend/internal/platform/config"
	"github.com/kaushik199501/food-delivery-app/backend/internal/platform/db"
	"github.com/kaushik199501/food-delivery-app/backend/internal/platform/events"
	"github.com/kaushik199501/food-delivery-app/backend/internal/platform/httpx"
	"github.com/kaushik199501/food-delivery-app/backend/internal/platform/observability"
	"github.com/kaushik199501/food-delivery-app/backend/internal/platform/people"
	"github.com/kaushik199501/food-delivery-app/backend/internal/platform/privacy"
)

const service = "orders"

func main() {
	log := observability.Logger(service)
	if err := run(log); err != nil {
		log.Error("exit", "err", err)
		os.Exit(1)
	}
}

// newPayments picks the payment gateway. Only the simulated one exists
// until a real gateway is chosen; it is refused in production unless
// PAYMENTS_ALLOW_SIM=1 says the environment is a test.
func newPayments(pool *pgxpool.Pool, log *slog.Logger) (*payments.Service, error) {
	prod := config.Env("APP_ENV", "dev") == "production"
	secret := config.Env("PAYMENTS_WEBHOOK_SECRET", "")
	if secret == "" {
		if prod {
			return nil, errors.New("PAYMENTS_WEBHOOK_SECRET is required in production")
		}
		secret = "dev-only-webhook-secret"
	}
	switch p := config.Env("PAYMENTS_PROVIDER", "sim"); p {
	case "sim":
		if prod && config.Env("PAYMENTS_ALLOW_SIM", "") != "1" {
			return nil, errors.New("the simulated gateway takes no real money; set PAYMENTS_ALLOW_SIM=1 to use it in production for testing")
		}
		log.Warn("payments: using the simulated gateway (no real money)")
		sim := payments.NewSim(pool, config.Env("PAYMENTS_PUBLIC_URL", ""), secret)
		schemes := strings.Split(config.Env("PAYMENTS_RETURN_SCHEMES", "fdcustomer,exp,exps"), ",")
		origins := strings.Split(config.Env("PAYMENTS_RETURN_ORIGINS", ""), ",")
		return payments.NewService(pool, sim, append(schemes, origins...), log), nil
	default:
		return nil, fmt.Errorf("unknown PAYMENTS_PROVIDER %q", p)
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
	observability.DBGauge(pool, "orders_outbox_unpublished", "Order events not yet sent to Kafka",
		`SELECT count(*) FROM orders.outbox WHERE published_at IS NULL`, log)
	observability.DBGauge(pool, "orders_waiting_accept_5m", "Orders placed over 5 minutes ago that no kitchen has accepted",
		`SELECT count(*) FROM orders.orders WHERE status = 'placed' AND placed_at < now() - interval '5 minutes'`, log)
	verifier.Audit = audit.New(pool, "orders", log) // every staff change (#30)

	internalKey := config.Env("INTERNAL_API_KEY", "")
	catalog := &orders.HTTPCatalog{BaseURL: config.Env("CATALOG_INTERNAL_URL", "http://localhost:8081"), InternalKey: internalKey}
	pay, err := newPayments(pool, log)
	if err != nil {
		return err
	}
	svc := orders.NewService(pool, catalog, orders.DefaultPricing(), pay, log)
	// Complaint photos (#27): private, on disk in dev, in the private S3 bucket in production.
	if bucket := config.Env("KYC_S3_BUCKET", ""); bucket != "" {
		s3, err := blob.NewS3(ctx, bucket)
		if err != nil {
			return err
		}
		svc.SetBlobs(s3)
	} else if config.Env("APP_ENV", "dev") == "production" {
		return errors.New("KYC_S3_BUCKET (private files) is required in production")
	} else {
		svc.SetBlobs(blob.Disk{Dir: config.Env("BLOB_DIR", "./data/blobs")})
	}
	giftSecret := config.Env("GIFT_CARD_SECRET", "")
	if giftSecret == "" {
		if config.Env("APP_ENV", "dev") == "production" {
			return errors.New("GIFT_CARD_SECRET is required in production")
		}
		giftSecret = "dev-only-gift-card-secret"
	}
	svc.SetGiftSecret(giftSecret)
	svc.SetWebURL(config.Env("CUSTOMER_WEB_URL", "http://localhost:3002"))
	// Till webhooks may go to this machine only on a laptop: a public test
	// server also runs as dev, and must switch it off.
	svc.SetPosCatalog(catalog, config.Env("APP_ENV", "dev") != "production" && config.Env("POS_LOCAL_WEBHOOKS", "true") == "true")
	svc.SetPeople(&people.HTTP{BaseURL: config.Env("IDENTITY_INTERNAL_URL", "http://localhost:8082"), InternalKey: internalKey})
	go svc.RunRisk(ctx)        // fraud checks (#53)
	go svc.RunPosWebhooks(ctx) // orders to restaurants' tills (#48)
	go pay.Run(ctx)
	go svc.RunPaymentExpiry(ctx)
	go svc.RunScheduled(ctx)                                                    // orders for a later slot reach their kitchens (#35)
	go svc.RunParties(ctx)                                                      // quotes expire, balances fall due, paid parties reach the kitchen (#43)
	go svc.RunPurchases(ctx)                                                    // memberships and gift cards about to end (#40, #42)
	go svc.RunGroupCleanup(ctx)                                                 // old shared carts (#38)
	go svc.RunAcceptTimeout(ctx)                                                // orders the kitchen never answered (#29)
	go privacy.RunErasures(ctx, pool, "orders", 15*time.Second, svc.Erase, log) // deleted accounts (#31)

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
	payments.NewHandler(pay, verifier, log).Routes(r)
	r.Group(func(r chi.Router) {
		r.Use(auth.InternalOnly(internalKey))
		h.InternalRoutes(r)
	})
	return httpx.Serve(ctx, log, config.Env("ORDERS_HTTP_ADDR", ":8083"), r)
}
