package orders

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/kaushik199501/food-delivery-app/backend/internal/payments"
)

func slotIn(d time.Duration) *time.Time {
	t := time.Now().Add(d).Truncate(SlotLength).Add(SlotLength)
	return &t
}

func (f *fixture) topUp(t *testing.T, cid uuid.UUID, paise int64) {
	t.Helper()
	if _, err := f.svc.pool.Exec(context.Background(), `INSERT INTO payments.wallets (customer_id, balance_paise) VALUES ($1, $2)`, cid, paise); err != nil {
		t.Fatal(err)
	}
}

func (f *fixture) topics(t *testing.T, id uuid.UUID) string {
	t.Helper()
	rows, err := f.svc.pool.Query(context.Background(), `SELECT topic, payload FROM orders.outbox WHERE key = $1 ORDER BY id`, id.String())
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var topic string
		var b []byte
		var e Event
		if err := rows.Scan(&topic, &b); err != nil {
			t.Fatal(err)
		}
		_ = json.Unmarshal(b, &e)
		out = append(out, strings.TrimPrefix(topic, "order.")+":"+e.Status)
	}
	return strings.Join(out, " ")
}

func TestScheduledOrder(t *testing.T) {
	f := setup(t)
	ctx := context.Background()
	cid, _ := f.customer.UserID()
	place := func(at *time.Time, key string) (*OrderView, error) {
		c := f.cart()
		c.ScheduledFor = at
		return f.svc.Place(ctx, cid, PlaceRequest{Cart: c, PaymentMethod: "cod", IdempotencyKey: key})
	}

	_, err := place(ptr(time.Now().Add(26*time.Hour).Truncate(SlotLength).Add(7*time.Minute)), "sched-odd-1")
	wantErr(t, err, "invalid_request")
	_, err = place(slotIn(80*time.Hour), "sched-far-1")
	wantErr(t, err, "invalid_request")
	_, err = place(ptr(time.Now().Truncate(SlotLength)), "sched-past-1")
	wantErr(t, err, "slot_unavailable")

	at := slotIn(5 * time.Hour)
	o, err := place(at, "sched-ok-1")
	if err != nil {
		t.Fatal(err)
	}
	if o.Status != StatusScheduled || !o.ScheduledFor.Equal(*at) || !o.ArriveBy.Equal(at.Add(SlotLength)) || !o.CanCancel {
		t.Fatalf("scheduled order: %+v", o)
	}
	// The kitchen doesn't see it yet, and the worker leaves it alone.
	if b, _ := f.svc.RestaurantBoard(ctx, f.owner, f.restaurant); len(b) != 0 {
		t.Fatal("a scheduled order is on the board")
	}
	if _, err := f.svc.Get(ctx, f.owner, o.ID); err == nil {
		t.Fatal("the restaurant can open a scheduled order")
	}
	if n, err := f.svc.ReleaseScheduled(ctx); n != 0 || err != nil {
		t.Fatalf("released %d, %v", n, err)
	}

	// Moving it: a stranger can't, the customer can.
	later := slotIn(8 * time.Hour)
	otherID, _ := f.other.UserID()
	_, err = f.svc.Reschedule(ctx, otherID, o.ID, *later)
	wantErr(t, err, "not_found")
	if o, err = f.svc.Reschedule(ctx, cid, o.ID, *later); err != nil || !o.ScheduledFor.Equal(*later) {
		t.Fatalf("reschedule: %+v %v", o, err)
	}
	f.cat.pc.Serviceability = &Serviceability{OpenNow: false, SameZone: true}
	_, err = f.svc.Reschedule(ctx, cid, o.ID, *at)
	wantErr(t, err, "slot_unavailable")
	_, err = place(at, "sched-shut-1")
	wantErr(t, err, "slot_unavailable")
	f.cat.pc.Serviceability = nil

	// Time to cook: it is placed, the kitchen's clock starts now.
	if _, err := f.svc.pool.Exec(ctx, `UPDATE orders.orders SET release_at = now() - interval '1 second', placed_at = now() - interval '6 hours' WHERE id = $1`, o.ID); err != nil {
		t.Fatal(err)
	}
	if n, err := f.svc.ReleaseScheduled(ctx); n != 1 || err != nil {
		t.Fatalf("released %d, %v", n, err)
	}
	b, _ := f.svc.RestaurantBoard(ctx, f.owner, f.restaurant)
	if len(b) != 1 || b[0].Status != StatusPlaced || b[0].ScheduledFor == nil || time.Since(b[0].PlacedAt) > time.Minute {
		t.Fatalf("board after release: %+v", b)
	}
	if got := f.topics(t, o.ID); got != "status_changed:scheduled status_changed:scheduled placed:placed" {
		t.Fatalf("events: %s", got)
	}
	_, err = f.svc.Reschedule(ctx, cid, o.ID, *later)
	wantErr(t, err, "too_late_to_change")
	// Accepted: still promised within the slot, not hours early.
	v, err := f.svc.Transition(ctx, f.owner, o.ID, Change{To: StatusAccepted, PrepMinutes: 20})
	if err != nil || !v.ArriveBy.Equal(later.Add(SlotLength)) {
		t.Fatalf("accepted: %+v %v", v, err)
	}
}

func TestScheduledPaidAndCancelled(t *testing.T) {
	f := setup(t)
	ctx := context.Background()
	cid, _ := f.customer.UserID()
	c := f.cart()
	c.ScheduledFor = slotIn(24 * time.Hour)
	o, err := f.svc.Place(ctx, cid, PlaceRequest{Cart: c, PaymentMethod: "online", IdempotencyKey: "sched-pay-1"})
	if err != nil || o.Status != StatusAwaitingPayment {
		t.Fatalf("%+v %v", o, err)
	}
	f.checkout(t, o.ID, "upi", "success")
	if o, err = f.svc.CheckPayment(ctx, cid, o.ID); err != nil || o.Status != StatusScheduled || o.PaymentStatus != "paid" {
		t.Fatalf("after paying: %+v %v", o, err)
	}
	o, err = f.svc.Transition(ctx, f.customer, o.ID, Change{To: StatusCancelled, Reason: "changed plans", RefundTo: payments.ToWallet})
	if err != nil || o.RefundPaise != o.Bill.TotalPaise {
		t.Fatalf("cancel: %+v %v", o, err)
	}
	if n, _ := f.svc.ReleaseScheduled(ctx); n != 0 {
		t.Fatal("a cancelled order was released")
	}
}

func TestPickupOrder(t *testing.T) {
	f := setup(t)
	ctx := context.Background()
	cid, _ := f.customer.UserID()
	c := f.cart()
	c.Address, c.TipPaise, c.Fulfilment = Address{}, 0, Pickup

	_, err := f.svc.Quote(ctx, cid, c)
	wantErr(t, err, "pickup_unavailable")
	f.cat.pc.Restaurant.OffersPickup = true
	tip := c
	tip.TipPaise = 1000
	_, err = f.svc.Quote(ctx, cid, tip)
	wantErr(t, err, "invalid_request")

	q, err := f.svc.Quote(ctx, cid, c)
	if err != nil {
		t.Fatal(err)
	}
	if b := q.Bill; b.DeliveryFeePaise != 0 || b.SmallCartFeePaise != 0 || b.SurgeFeePaise != 0 || b.DistanceM != 0 || q.EtaMinutes != 20 {
		t.Fatalf("pickup quote: %+v", q)
	}
	_, err = f.svc.Place(ctx, cid, PlaceRequest{Cart: c, PaymentMethod: "cod", IdempotencyKey: "pickup-cod-1"})
	wantErr(t, err, "prepay_only")

	f.topUp(t, cid, q.Bill.TotalPaise)
	o, err := f.svc.Place(ctx, cid, PlaceRequest{Cart: c, PaymentMethod: "wallet", IdempotencyKey: "pickup-ok-1"})
	if err != nil {
		t.Fatal(err)
	}
	if o.Fulfilment != Pickup || o.DeliveryOTP == "" || o.DeliveryLat != o.RestaurantLat {
		t.Fatalf("%+v", o)
	}
	for _, to := range []Change{{To: StatusAccepted, PrepMinutes: 15}, {To: StatusReady}} {
		if _, err := f.svc.Transition(ctx, f.owner, o.ID, to); err != nil {
			t.Fatal(err)
		}
	}
	_, err = f.svc.Transition(ctx, f.owner, o.ID, Change{To: StatusPickedUp, OTP: "nope"})
	wantErr(t, err, "wrong_otp")
	v, err := f.svc.Transition(ctx, f.owner, o.ID, Change{To: StatusPickedUp, OTP: o.DeliveryOTP})
	if err != nil || v.Status != StatusDelivered || v.DeliveryOTP != "" {
		t.Fatalf("handover: %+v %v", v, err)
	}
}

func TestGiftOrder(t *testing.T) {
	f := setup(t)
	f.svc.SetWebURL("https://food.test/")
	ctx := context.Background()
	cid, _ := f.customer.UserID()
	req := PlaceRequest{Cart: f.cart(), PaymentMethod: "cod", IdempotencyKey: "gift-ok-1",
		Receiver: &Receiver{Name: " Mitali ", Phone: "98300 11223", Message: "Happy birthday!", HideBill: true}}
	_, err := f.svc.Place(ctx, cid, req)
	wantErr(t, err, "prepay_only")
	bad := req
	bad.Receiver = &Receiver{Name: "Mitali", Phone: "12345"}
	_, err = f.svc.Place(ctx, cid, bad)
	wantErr(t, err, "invalid_request")

	f.topUp(t, cid, 200000)
	req.PaymentMethod = "wallet"
	o, err := f.svc.Place(ctx, cid, req)
	if err != nil {
		t.Fatal(err)
	}
	token, ok := strings.CutPrefix(o.TrackURL, "https://food.test/t/")
	if !ok || len(token) != 24 || o.Receiver.Name != "Mitali" || o.Receiver.Phone != "+919830011223" {
		t.Fatalf("%+v %+v", o, o.Receiver)
	}
	tr, err := f.svc.Track(ctx, token)
	if err != nil || tr.TotalPaise != nil || tr.CashDuePaise != 0 || tr.Message != "Happy birthday!" || tr.DeliveryOTP != o.DeliveryOTP || len(tr.Items) != 2 {
		t.Fatalf("track: %+v %v", tr, err)
	}
	_, err = f.svc.Track(ctx, strings.Repeat("A", 24))
	wantErr(t, err, "not_found")

	// The restaurant learns only to leave the bill out; the rider gets the number until delivery.
	b, _ := f.svc.RestaurantBoard(ctx, f.owner, f.restaurant)
	if len(b) != 1 || b[0].Receiver != nil || !b[0].HideBill || b[0].TrackURL != "" {
		t.Fatalf("board: %+v", b)
	}
	if _, err := f.svc.Transition(ctx, f.owner, o.ID, Change{To: StatusAccepted, PrepMinutes: 15}); err != nil {
		t.Fatal(err)
	}
	if err := f.svc.AssignRider(ctx, o.ID, f.riderID); err != nil {
		t.Fatal(err)
	}
	trips, _ := f.svc.RiderTrips(ctx, f.riderID)
	if len(trips) != 1 || trips[0].Receiver.Phone != "+919830011223" || trips[0].Receiver.Message != "" {
		t.Fatalf("trips: %+v", trips)
	}
	if _, err := f.svc.pool.Exec(ctx, `UPDATE orders.orders SET status = 'delivered', delivered_at = now() - interval '25 hours' WHERE id = $1`, o.ID); err != nil {
		t.Fatal(err)
	}
	_, err = f.svc.Track(ctx, token)
	wantErr(t, err, "not_found")
	if v, _ := f.svc.Get(ctx, f.rider, o.ID); v.Receiver.Phone != "" {
		t.Fatal("the rider keeps the receiver's number after delivery")
	}
}
