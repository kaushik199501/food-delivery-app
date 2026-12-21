package identity

import (
	"context"
	"log/slog"
)

// SMSSender delivers OTP messages. The real provider is not chosen yet.
type SMSSender interface {
	SendOTP(ctx context.Context, phone, code string) error
}

// LogSMS writes OTPs to the log. Development only: main refuses to use it
// when APP_ENV=production.
type LogSMS struct{ Log *slog.Logger }

func (l LogSMS) SendOTP(_ context.Context, phone, code string) error {
	l.Log.Info("DEV SMS: OTP", "phone", phone, "code", code)
	return nil
}
