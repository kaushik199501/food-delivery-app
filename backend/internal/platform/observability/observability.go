// Package observability sets up logging and error reporting.
package observability

import (
	"log/slog"
	"os"
	"time"

	"github.com/getsentry/sentry-go"
)

// Logger returns a JSON logger tagged with the service name.
func Logger(service string) *slog.Logger {
	return slog.New(slog.NewJSONHandler(os.Stdout, nil)).With("service", service)
}

// InitSentry turns on error reporting when dsn is set. It returns a flush
// function to defer. Only errors are sent; no session replay, no request bodies.
func InitSentry(dsn, env, service string) (flush func(), err error) {
	if dsn == "" {
		return func() {}, nil
	}
	err = sentry.Init(sentry.ClientOptions{
		Dsn:            dsn,
		Environment:    env,
		ServerName:     service,
		SendDefaultPII: false,
	})
	if err != nil {
		return func() {}, err
	}
	return func() { sentry.Flush(2 * time.Second) }, nil
}
