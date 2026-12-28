// Command identity runs the identity service: OTP and staff logins, tokens.
package main

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"os"

	"github.com/redis/go-redis/v9"

	"github.com/kaushik199501/food-delivery-app/backend/internal/identity"
	"github.com/kaushik199501/food-delivery-app/backend/internal/platform/auth"
	"github.com/kaushik199501/food-delivery-app/backend/internal/platform/config"
	"github.com/kaushik199501/food-delivery-app/backend/internal/platform/db"
	"github.com/kaushik199501/food-delivery-app/backend/internal/platform/geo"
	"github.com/kaushik199501/food-delivery-app/backend/internal/platform/httpx"
	"github.com/kaushik199501/food-delivery-app/backend/internal/platform/observability"
)

const service = "identity"

func main() {
	log := observability.Logger(service)
	if err := run(context.Background(), log); err != nil {
		log.Error("exit", "err", err)
		os.Exit(1)
	}
}

func run(ctx context.Context, log *slog.Logger) error {
	env := config.Env("APP_ENV", "dev")
	flush, err := observability.InitSentry(config.Env("SENTRY_DSN", ""), env, service)
	if err != nil {
		return err
	}
	defer flush()

	need := func(k string) string {
		v, e := config.MustEnv(k)
		if e != nil && err == nil {
			err = e
		}
		return v
	}
	dbURL, redisURL := need("DATABASE_URL"), need("REDIS_URL")
	jwtKey, encKey, pepper := need("AUTH_JWT_PRIVATE_KEY"), need("IDENTITY_ENC_KEY"), need("IDENTITY_OTP_PEPPER")
	if err != nil {
		return err
	}

	var sms identity.SMSSender = identity.LogSMS{Log: log}
	if env == "production" {
		return errors.New("no SMS provider configured; refusing to log OTPs in production")
	}

	pool, err := db.Open(ctx, dbURL)
	if err != nil {
		return err
	}
	defer pool.Close()
	// Metrics on METRICS_ADDR for Prometheus (#31); never public.
	observability.ServeMetrics(ctx, config.Env("METRICS_ADDR", ""), log)
	observability.DBGauge(pool, "privacy_erasures_overdue", "Deleted accounts some service has not erased after an hour",
		`SELECT count(*) FROM privacy.erasures e WHERE e.requested_at < now() - interval '1 hour' AND (SELECT count(*) FROM privacy.erasure_steps s WHERE s.user_id = e.user_id) < 5`, log)

	opt, err := redis.ParseURL(redisURL)
	if err != nil {
		return err
	}
	rdb := redis.NewClient(opt)
	defer rdb.Close()
	if err := rdb.Ping(ctx).Err(); err != nil {
		return err
	}

	signer, err := auth.NewSigner(jwtKey)
	if err != nil {
		return err
	}
	cfg := identity.DefaultConfig()
	cfg.OTPPepper, cfg.EncKeyB64 = []byte(pepper), encKey
	svc, err := identity.NewService(pool, rdb, sms, signer, cfg, log)
	if err != nil {
		return err
	}
	// Account deletion asks orders about open orders and the wallet (#31).
	svc.SetOrders(&identity.HTTPOrders{BaseURL: config.Env("ORDERS_INTERNAL_URL", "http://localhost:8083"), InternalKey: config.Env("INTERNAL_API_KEY", "")})
	// Map lookups for the address check. Without a key the check still runs,
	// just without "the pin is somewhere else" warnings.
	if key := config.Env("MAPPLS_REST_KEY", ""); key != "" {
		svc.SetPlaces(geo.CachedPlaces{Next: geo.Mappls{Key: key}, Redis: rdb})
	} else {
		log.Info("MAPPLS_REST_KEY not set: address pins are not checked against the map")
	}

	r := httpx.NewRouter(log)
	r.Get("/healthz", func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusOK) })
	r.Get("/readyz", func(w http.ResponseWriter, r *http.Request) {
		if pool.Ping(r.Context()) != nil || rdb.Ping(r.Context()).Err() != nil {
			httpx.Fail(w, http.StatusServiceUnavailable, "not_ready", "dependency unreachable")
			return
		}
		w.WriteHeader(http.StatusOK)
	})
	h := identity.NewHandler(svc, log)
	h.Routes(r)
	h.InternalRoutes(r, config.Env("INTERNAL_API_KEY", ""))

	return httpx.Serve(ctx, log, config.Env("IDENTITY_HTTP_ADDR", ":8082"), r)
}
