// Command catalog runs the catalog service: restaurant discovery and menus.
package main

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"os"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/twmb/franz-go/pkg/kgo"

	"github.com/kaushik199501/food-delivery-app/backend/internal/catalog"
	"github.com/kaushik199501/food-delivery-app/backend/internal/catalog/catalogdb"
	"github.com/kaushik199501/food-delivery-app/backend/internal/platform/audit"
	"github.com/kaushik199501/food-delivery-app/backend/internal/platform/auth"
	"github.com/kaushik199501/food-delivery-app/backend/internal/platform/blob"
	"github.com/kaushik199501/food-delivery-app/backend/internal/platform/cache"
	"github.com/kaushik199501/food-delivery-app/backend/internal/platform/config"
	"github.com/kaushik199501/food-delivery-app/backend/internal/platform/db"
	"github.com/kaushik199501/food-delivery-app/backend/internal/platform/events"
	"github.com/kaushik199501/food-delivery-app/backend/internal/platform/httpx"
	"github.com/kaushik199501/food-delivery-app/backend/internal/platform/observability"
	"github.com/kaushik199501/food-delivery-app/backend/internal/platform/privacy"
	"github.com/kaushik199501/food-delivery-app/backend/internal/platform/seal"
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
	// Metrics on METRICS_ADDR for Prometheus (#31); never public.
	observability.ServeMetrics(ctx, config.Env("METRICS_ADDR", ""), log)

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

	// Sponsored listings (#46). The key only signs ad links and hashes visitors.
	internalKey := config.Env("INTERNAL_API_KEY", "")
	ads := catalog.NewAds(pool, svc, internalKey, log)

	// Ratings from orders keep each restaurant's average current (#28);
	// restaurants that keep missing orders are paused (#29).
	ctx, stop := context.WithCancel(ctx)
	defer stop()
	consumer, err := events.NewConsumer(config.Env("KAFKA_BROKERS", "localhost:9092"), "catalog", catalog.TopicRated, catalog.TopicMissed, catalog.TopicOrder)
	if err != nil {
		return err
	}
	defer consumer.Close()
	go func() {
		err := events.Consume(ctx, consumer, func(ctx context.Context, r *kgo.Record) error {
			return svc.HandleEvent(ctx, r.Topic, r.Value)
		})
		if err != nil {
			log.Error("catalog: rating consumer stopped", "err", err)
			stop()
		}
	}()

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
	verifier.Audit = audit.New(pool, "catalog", log) // every staff change (#30)
	h := catalog.NewHandler(svc, verifier, log)
	h.Routes(r)
	h.FavouriteRoutes(r, catalog.NewFavourites(pool, svc))
	visits := catalog.NewVisits(pool, c, internalKey, log) // menu visits for owners' insights (#47)
	visitsDone := make(chan struct{})
	go func() { defer close(visitsDone); visits.Run(ctx) }()
	defer func() { stop(); <-visitsDone }()
	h.VisitRoutes(r, visits)
	adsDone := make(chan struct{})
	go func() { defer close(adsDone); ads.Run(ctx) }()
	defer func() { stop(); <-adsDone }()                                                     // save the last views before the pool closes
	go privacy.RunErasures(ctx, pool, "catalog", 15*time.Second, catalog.EraseCustomer, log) // deleted accounts (#31)
	h.AdRoutes(r, ads)
	h.FlagRoutes(r, catalog.NewFlags(pool, svc, log))

	onboarding, err := newOnboarding(ctx, pool, svc, log)
	if err != nil {
		return err
	}
	catalog.NewOnboardingHandler(onboarding, verifier, log).Routes(r)
	media, mediaBase, err := newMedia(ctx, r)
	if err != nil {
		return err
	}
	menu := catalog.NewMenuHandler(catalog.NewMenuEditor(pool, svc, media, mediaBase, log), verifier, log)
	menu.Routes(r)
	catalog.NewBannerHandler(catalog.NewBannerAdmin(pool, svc, media, mediaBase, log), verifier, log).Routes(r)
	r.Group(func(r chi.Router) {
		r.Use(auth.InternalOnly(internalKey))
		h.InternalRoutes(r)
		h.AdInternalRoutes(r, ads)
		h.VisitInternalRoutes(r, visits)
		menu.PosInternalRoutes(r) // tills (#48)
	})

	return httpx.Serve(ctx, log, config.Env("CATALOG_HTTP_ADDR", ":8081"), r)
}

// newMedia is where dish photos and banners go: a public S3 bucket behind the
// CDN in production (MEDIA_S3_BUCKET + MEDIA_BASE_URL); in development a
// folder that catalog serves itself at /media/.
func newMedia(ctx context.Context, r chi.Router) (blob.Store, string, error) {
	base := config.Env("MEDIA_BASE_URL", "")
	if bucket := config.Env("MEDIA_S3_BUCKET", ""); bucket != "" {
		if base == "" {
			return nil, "", errors.New("MEDIA_BASE_URL is required with MEDIA_S3_BUCKET")
		}
		s3, err := blob.NewS3(ctx, bucket)
		if err != nil {
			return nil, "", err
		}
		s3.CacheControl = "public, max-age=31536000, immutable"
		return s3, base, nil
	}
	if config.Env("APP_ENV", "dev") == "production" {
		return nil, "", errors.New("MEDIA_S3_BUCKET is required in production")
	}
	store := blob.Disk{Dir: config.Env("MEDIA_DIR", "./data/media")}
	catalog.MediaRoutes(r, store)
	if base == "" {
		base = "http://localhost:8081/media"
	}
	return store, base, nil
}

// devKYCKey is used only outside production when KYC_ENCRYPTION_KEY is unset,
// so old .env files keep working. Never use it for real data.
const devKYCKey = "ZGV2LW9ubHkta3ljLWtleS1kby1ub3QtdXNlLTMyYnk="

func newOnboarding(ctx context.Context, pool *pgxpool.Pool, svc *catalog.Service, log *slog.Logger) (*catalog.Onboarding, error) {
	prod := config.Env("APP_ENV", "dev") == "production"
	key := config.Env("KYC_ENCRYPTION_KEY", "")
	if key == "" {
		if prod {
			return nil, errors.New("KYC_ENCRYPTION_KEY is required in production")
		}
		log.Warn("KYC_ENCRYPTION_KEY not set; using the development key")
		key = devKYCKey
	}
	box, err := seal.New(key)
	if err != nil {
		return nil, err
	}
	var store blob.Store
	if bucket := config.Env("KYC_S3_BUCKET", ""); bucket != "" {
		s3, err := blob.NewS3(ctx, bucket)
		if err != nil {
			return nil, err
		}
		store = s3
	} else {
		if prod {
			return nil, errors.New("KYC_S3_BUCKET is required in production")
		}
		store = blob.Disk{Dir: config.Env("BLOB_DIR", "./data/blobs")}
	}
	// No verification provider is chosen yet (issue #18): numbers are format
	// checked and the provider calls are simulated.
	log.Warn("KYC verification is simulated")
	id := &catalog.HTTPIdentity{BaseURL: config.Env("IDENTITY_INTERNAL_URL", "http://localhost:8082"), InternalKey: config.Env("INTERNAL_API_KEY", "")}
	return catalog.NewOnboarding(pool, svc, store, box, catalog.SimulatedVerifier{}, id, log), nil
}
