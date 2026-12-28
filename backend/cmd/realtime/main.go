// Command realtime runs the Socket.IO gateway that pushes live order,
// offer and rider-location updates to the apps.
package main

import (
	"context"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"syscall"

	"github.com/twmb/franz-go/pkg/kgo"
	sioredis "github.com/zishang520/socket.io/adapters/redis/v3"
	"github.com/zishang520/socket.io/adapters/redis/v3/adapter"

	"github.com/kaushik199501/food-delivery-app/backend/internal/platform/auth"
	"github.com/kaushik199501/food-delivery-app/backend/internal/platform/cache"
	"github.com/kaushik199501/food-delivery-app/backend/internal/platform/config"
	"github.com/kaushik199501/food-delivery-app/backend/internal/platform/events"
	"github.com/kaushik199501/food-delivery-app/backend/internal/platform/httpx"
	"github.com/kaushik199501/food-delivery-app/backend/internal/platform/observability"
	"github.com/kaushik199501/food-delivery-app/backend/internal/realtime"
)

const service = "realtime"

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
	observability.ServeMetrics(ctx, config.Env("METRICS_ADDR", ""), log)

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
	rc, err := cache.NewRedis(ctx, redisURL)
	if err != nil {
		return err
	}
	defer rc.Client.Close()
	sioRedis := sioredis.NewRedisClient(ctx, rc.Client)
	sioRedis.On("error", func(a ...any) { log.Warn("realtime: redis adapter", "err", fmt.Sprint(a...)) })

	var origins []string
	if v := config.Env("REALTIME_CORS_ORIGINS", ""); v != "" {
		origins = strings.Split(v, ",")
	}
	// The sharded adapter (SPUBLISH/SSUBSCRIBE, Redis 7+) rather than the
	// classic one: the classic Go adapter drops broadcasts that target several
	// rooms at once on the other instances, and every order update does that.
	// Static mode: every instance gets every broadcast on 2 shared channels and
	// filters locally. Dynamic mode would open one Redis connection per room.
	sioOpts := adapter.DefaultShardedRedisAdapterOptions()
	sioOpts.SetSubscriptionMode(sioredis.StaticSubscriptionMode)
	gw := realtime.New(verifier,
		&realtime.HTTPOrderAccess{OrdersURL: config.Env("ORDERS_URL", "http://localhost:8083")},
		realtime.Options{
			Adapter:     &adapter.ShardedRedisAdapterBuilder{Redis: sioRedis, Opts: sioOpts},
			CORSOrigins: origins,
		}, log)
	defer gw.Close()

	consumer, err := events.NewConsumer(config.Env("KAFKA_BROKERS", "localhost:9092"), "realtime", realtime.Topics...)
	if err != nil {
		return err
	}
	defer consumer.Close()
	go func() {
		err := events.Consume(ctx, consumer, func(_ context.Context, r *kgo.Record) error {
			if err := gw.Forward(r.Topic, r.Value); err != nil {
				log.Warn("realtime: message dropped", "topic", r.Topic, "err", err)
			}
			return nil
		})
		if err != nil {
			log.Error("realtime: consumer stopped", "err", err)
			stop()
		}
	}()

	r := httpx.NewRouter(log)
	r.Get("/healthz", func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusOK) })
	r.Get("/readyz", func(w http.ResponseWriter, r *http.Request) {
		if rc.Client.Ping(r.Context()).Err() != nil {
			httpx.Fail(w, http.StatusServiceUnavailable, "not_ready", "redis unreachable")
			return
		}
		w.WriteHeader(http.StatusOK)
	})
	// Socket.IO sits outside the router: its long-polling and WebSocket
	// connections must not get the router's 15 s request timeout.
	mux := http.NewServeMux()
	mux.Handle("/socket.io/", gw.Handler())
	mux.Handle("/", r)
	return httpx.Serve(ctx, log, config.Env("REALTIME_HTTP_ADDR", ":8085"), mux)
}
