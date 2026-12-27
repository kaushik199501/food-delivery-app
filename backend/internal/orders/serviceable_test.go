package orders

import (
	"testing"
	"time"
)

func TestServiceable(t *testing.T) {
	open := func() *Serviceability {
		s := &Serviceability{OpenNow: true, SameZone: true}
		s.Zone.Status = "ok"
		return s
	}
	if err := serviceable(nil); err != nil {
		t.Fatal(err)
	}
	if err := serviceable(open()); err != nil {
		t.Fatal(err)
	}
	out := open()
	out.Zone.Status = "outside"
	wantErrCode(t, serviceable(out), "not_serviceable")
	paused := open()
	paused.Zone.Status, paused.Zone.Reason = "paused", "Heavy rain"
	err := serviceable(paused)
	wantErrCode(t, err, "zone_paused")
	if err.(*Error).Message != "we've paused deliveries in this area for a while: Heavy rain" {
		t.Fatalf("message %q", err.(*Error).Message)
	}
	other := open()
	other.SameZone = false
	wantErrCode(t, serviceable(other), "not_serviceable")
	closed := open()
	closed.OpenNow = false
	at := time.Date(2027, 1, 4, 5, 30, 0, 0, time.UTC) // 11:00 IST Monday
	closed.OpensAt = &at
	err = serviceable(closed)
	wantErrCode(t, err, "restaurant_closed")
	if err.(*Error).Message != "the restaurant is closed now; it opens at 11:00 AM Mon" {
		t.Fatalf("message %q", err.(*Error).Message)
	}
}

func wantErrCode(t *testing.T, err error, code string) {
	t.Helper()
	e, ok := err.(*Error)
	if !ok || e.Code != code {
		t.Fatalf("want %s, got %v", code, err)
	}
}
