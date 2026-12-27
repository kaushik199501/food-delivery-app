package dispatch

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"
)

func TestAdminSettings(t *testing.T) {
	f := setup(t)
	ctx := context.Background()
	if _, err := f.svc.pool.Exec(ctx, `TRUNCATE dispatch.settings`); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _, _ = f.svc.pool.Exec(context.Background(), `TRUNCATE dispatch.settings`) })

	if got := f.svc.Rules(ctx).OfferTTL; got != 30*time.Second {
		t.Fatalf("default ttl %v", got)
	}
	v := f.svc.Settings(ctx)
	v.OfferTTLSeconds = 5
	var e *Error
	if err := f.svc.SetSettings(ctx, v, uuid.New()); !errors.As(err, &e) || e.Code != "invalid_request" {
		t.Fatalf("5 s offer accepted: %v", err)
	}
	v.OfferTTLSeconds, v.BasePayoutPaise = 45, 3000
	if err := f.svc.SetSettings(ctx, v, uuid.New()); err != nil {
		t.Fatal(err)
	}
	r := f.svc.Rules(ctx)
	if r.OfferTTL != 45*time.Second || r.BasePayoutPaise != 3000 || len(r.RadiiM) != 3 {
		t.Fatalf("rules after change: %+v", r)
	}

	// The next offer round uses the new time limit.
	order := uuid.New()
	rider := f.online(t, 200)
	if err := f.svc.HandleOrderEvent(ctx, accepted(order)); err != nil {
		t.Fatal(err)
	}
	if err := f.svc.DueRounds(ctx); err != nil {
		t.Fatal(err)
	}
	offers, err := f.svc.Offers(ctx, rider)
	if err != nil || len(offers) != 1 {
		t.Fatalf("offers: %v %v", offers, err)
	}
	if left := offers[0].ExpiresAt.Sub(*f.clock).Round(time.Second); left != 45*time.Second {
		t.Fatalf("offer lasts %v, want 45s", left)
	}
}
