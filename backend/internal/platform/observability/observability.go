// Package observability sets up logging, error reporting (Sentry) and
// metrics (Prometheus) for every service (#31).
package observability

import (
	"context"
	"fmt"
	"log/slog"
	"os"
	"time"

	"github.com/getsentry/sentry-go"
)

// Logger returns a JSON logger tagged with the service name. Error-level
// lines also go to Sentry once InitSentry has run with a DSN.
func Logger(service string) *slog.Logger {
	return slog.New(sentryHandler{slog.NewJSONHandler(os.Stdout, nil)}).With("service", service)
}

// InitSentry turns on error reporting when dsn is set. It returns a flush
// function to defer. Only errors are sent: no session replay, no request
// bodies, no personal data (SendDefaultPII off, IPs dropped).
func InitSentry(dsn, env, service string) (flush func(), err error) {
	if dsn == "" {
		return func() {}, nil
	}
	err = sentry.Init(sentry.ClientOptions{
		Dsn:            dsn,
		Environment:    env,
		ServerName:     service,
		SendDefaultPII: false,
		BeforeSend: func(e *sentry.Event, _ *sentry.EventHint) *sentry.Event {
			if e.Request != nil {
				e.Request.Cookies, e.Request.Data, e.Request.Headers = "", "", nil
			}
			e.User = sentry.User{ID: e.User.ID}
			return e
		},
	})
	if err != nil {
		return func() {}, err
	}
	return func() { sentry.Flush(2 * time.Second) }, nil
}

// sentryHandler forwards error-level log lines to Sentry, with their
// attributes as context, so every "something failed" log is also an alert.
type sentryHandler struct{ slog.Handler }

func (h sentryHandler) Handle(ctx context.Context, r slog.Record) error {
	if r.Level >= slog.LevelError && sentry.CurrentHub().Client() != nil {
		extra := map[string]any{}
		var cause error
		r.Attrs(func(a slog.Attr) bool {
			if e, ok := a.Value.Any().(error); ok && cause == nil {
				cause = e
			}
			extra[a.Key] = a.Value.String()
			return true
		})
		sentry.WithScope(func(s *sentry.Scope) {
			s.SetContext("log", extra)
			s.SetTag("log_message", r.Message)
			if cause != nil {
				sentry.CaptureException(fmt.Errorf("%s: %w", r.Message, cause))
			} else {
				sentry.CaptureMessage(r.Message)
			}
		})
	}
	return h.Handler.Handle(ctx, r)
}

func (h sentryHandler) WithAttrs(as []slog.Attr) slog.Handler {
	return sentryHandler{h.Handler.WithAttrs(as)}
}

func (h sentryHandler) WithGroup(name string) slog.Handler {
	return sentryHandler{h.Handler.WithGroup(name)}
}
