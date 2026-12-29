package orders

import (
	"context"
	"slices"
	"testing"
	"time"

	"github.com/google/uuid"
)

func TestAnalytics(t *testing.T) {
	f := setup(t)
	ctx := context.Background()
	f.sql(t, `TRUNCATE orders.orders CASCADE`)
	north, south := uuid.New(), uuid.New()
	add := func(customer uuid.UUID, zone *uuid.UUID, at, status, reason, fulfilment string, minutes int) {
		t.Helper()
		f.sql(t, `INSERT INTO orders.orders (code, customer_id, restaurant_id, restaurant_name, restaurant_lat, restaurant_lng, status, items_total_paise,
				restaurant_discount_paise, discount_paise, delivery_fee_paise, platform_fee_paise, tax_paise, total_paise, payment_method, delivery_address, delivery_lat,
				delivery_lng, distance_m, delivery_otp, pickup_otp, idempotency_key, placed_at, delivered_at, eta_minutes, zone_id, cancel_reason, fulfilment)
			VALUES ($1::text, $2, $3, 'T', 22.5, 88.3, $4, 20000, 1000, 1000, 0, 0, 0, 19000, 'online', '', 22.5, 88.3, 1000, '1', '1', $1::text, $5::timestamptz,
				CASE WHEN $4 = 'delivered' THEN $5::timestamptz + $6 * interval '1 minute' END, 40, $7, $8, $9)`,
			uuid.NewString(), customer, f.restaurant, status, at, minutes, zone, reason, fulfilment)
	}
	a, b, c := uuid.New(), uuid.New(), uuid.New()
	add(a, &north, "2026-10-05T00:10:00+05:30", "delivered", "", "delivery", 30) // still 4 October in UTC
	add(b, &north, "2026-10-05T23:50:00+05:30", "delivered", "", "delivery", 50) // late, after midnight
	add(a, &north, "2026-10-05T12:00:00+05:30", "delivered", "", "pickup", 10)   // no rider: not timed
	add(b, &south, "2026-10-05T12:00:00+05:30", "cancelled", "changed my mind", "delivery", 0)
	add(b, &south, "2026-10-05T12:00:00+05:30", "cancelled", reasonUnpaid, "delivery", 0) // never an order
	add(c, nil, "2026-10-06T12:00:00+05:30", "rejected", "too_busy", "delivery", 0)
	add(c, &south, "2026-10-13T12:00:00+05:30", "delivered", "", "delivery", 20)
	add(a, &south, "2026-10-14T12:00:00+05:30", "delivered", "", "delivery", 20)
	add(a, &north, "2026-10-26T12:00:00+05:30", "delivered", "", "delivery", 20)

	got, err := f.svc.Analytics(ctx, "2026-10-05", "2026-10-06")
	if err != nil || len(got.Rows) != 3 || len(got.Reasons) != 2 {
		t.Fatalf("got %+v, %v", got, err)
	}
	for _, r := range got.Rows {
		switch {
		case r.ZoneID == nil:
			if r.Day != "2026-10-06" || r.Orders != 1 || r.Rejected != 1 {
				t.Errorf("no zone: %+v", r)
			}
		case *r.ZoneID == north:
			if r.Day != "2026-10-05" || r.Delivered != 3 || r.SalesPaise != 57000 || r.Timed != 2 || r.DeliverySeconds != 80*60 || r.Late != 1 {
				t.Errorf("north: %+v", r)
			}
		default:
			if r.Orders != 1 || r.Cancelled != 1 || r.SalesPaise != 0 {
				t.Errorf("south: %+v", r)
			}
		}
	}
	for _, bad := range [][2]string{{"", "2026-10-06"}, {"2026-10-07", "2026-10-06"}, {"2025-10-05", "2026-10-06"}} {
		_, err := f.svc.Analytics(ctx, bad[0], bad[1])
		wantErr(t, err, "invalid_request")
	}

	now := time.Date(2026, 10, 28, 10, 0, 0, 0, kolkata) // a Wednesday
	weeks, err := f.svc.Cohorts(ctx, "week", nil, now)
	if err != nil || len(weeks) != 8 {
		t.Fatalf("weeks %+v, %v", weeks, err)
	}
	// Week of 5 October: a and b were new; only a came back, a week and three weeks later.
	if w := weeks[4]; w.Start != "2026-10-05" || !slices.Equal(w.Active, []int{2, 1, 0, 1}) {
		t.Errorf("first week %+v", w)
	}
	if w := weeks[5]; w.Start != "2026-10-12" || !slices.Equal(w.Active, []int{1, 0, 0}) {
		t.Errorf("second week %+v", w)
	}
	months, err := f.svc.Cohorts(ctx, "month", &south, now) // a began in the north
	if err != nil || len(months) != 6 || months[5].Start != "2026-10-01" || !slices.Equal(months[5].Active, []int{1}) {
		t.Errorf("months %+v, %v", months, err)
	}
	_, err = f.svc.Cohorts(ctx, "day", nil, now)
	wantErr(t, err, "invalid_request")
}
