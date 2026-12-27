package orders

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"os"
	"testing"

	"github.com/google/uuid"

	"github.com/kaushik199501/food-delivery-app/backend/internal/platform/auth"
	"github.com/kaushik199501/food-delivery-app/backend/internal/platform/db"
	"github.com/kaushik199501/food-delivery-app/backend/internal/platform/geo"
)

type fakeItem struct {
	Name       string
	PricePaise int64
	Available  bool
	// Sizes by ID with their prices; a dish with sizes needs one.
	Sizes map[uuid.UUID]int64
}

// fakeCatalog prices lines like the catalog does, from a small menu.
type fakeCatalog struct {
	pc   *PriceCheck
	menu map[uuid.UUID]fakeItem
}

func (f *fakeCatalog) PriceCheck(_ context.Context, rid uuid.UUID, lines []CartLine, _ geo.Point) (*PriceCheck, error) {
	if rid != f.pc.Restaurant.ID {
		return nil, ErrRestaurantNotFound
	}
	out := *f.pc
	out.Lines = nil
	for _, l := range lines {
		it, ok := f.menu[l.ItemID]
		pl := CatalogLine{ItemID: l.ItemID, Name: it.Name, UnitPricePaise: it.PricePaise, AddonIDs: []uuid.UUID{}}
		switch {
		case !ok || !it.Available:
			pl.Problem = "unavailable"
		case len(it.Sizes) > 0:
			price, ok := it.Sizes[uuidOr(l.VariantID)]
			if !ok {
				pl.Problem = "options"
			} else {
				pl.UnitPricePaise, pl.VariantID, pl.Options = price, l.VariantID, "Full"
			}
		case l.VariantID != nil:
			pl.Problem = "options"
		}
		out.Lines = append(out.Lines, pl)
	}
	return &out, nil
}

func uuidOr(id *uuid.UUID) uuid.UUID {
	if id == nil {
		return uuid.Nil
	}
	return *id
}

type fixture struct {
	svc        *Service
	cat        *fakeCatalog
	restaurant uuid.UUID
	biryani    uuid.UUID
	kebab      uuid.UUID
	customer   *auth.Claims
	other      *auth.Claims
	owner      *auth.Claims
	rider      *auth.Claims
	riderID    uuid.UUID
}

func claims(app string, roles ...auth.Role) *auth.Claims {
	c := &auth.Claims{App: app, Roles: roles}
	c.Subject = uuid.NewString()
	return c
}

func setup(t *testing.T) *fixture {
	t.Helper()
	url := os.Getenv("DATABASE_URL")
	if url == "" {
		t.Skip("DATABASE_URL not set")
	}
	ctx := context.Background()
	pool, err := db.Open(ctx, url)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	if _, err := pool.Exec(ctx, `TRUNCATE orders.orders, orders.outbox, orders.coupons CASCADE`); err != nil {
		t.Fatal(err)
	}
	f := &fixture{restaurant: uuid.New(), biryani: uuid.New(), kebab: uuid.New()}
	f.cat = &fakeCatalog{
		pc: &PriceCheck{
			Restaurant: CatalogRestaurant{ID: f.restaurant, Name: "Nawabi Handi", Lat: 22.5646, Lng: 88.3510, IsAcceptingOrders: true, PrepTimeMinutes: 20},
		},
		menu: map[uuid.UUID]fakeItem{
			f.biryani: {Name: "Mutton Biryani", PricePaise: 34000, Available: true},
			f.kebab:   {Name: "Reshmi Kebab", PricePaise: 26000, Available: true},
		},
	}
	f.svc = NewService(pool, f.cat, DefaultPricing(), slog.New(slog.NewTextHandler(io.Discard, nil)))
	f.customer = claims("customer", auth.Role{Name: auth.RoleCustomer})
	f.other = claims("customer", auth.Role{Name: auth.RoleCustomer})
	rid := f.restaurant
	f.owner = claims("restaurant", auth.Role{Name: auth.RoleRestaurantOwner, Scope: &rid})
	f.rider = claims("rider", auth.Role{Name: auth.RoleRider})
	f.riderID, _ = f.rider.UserID()
	return f
}

func (f *fixture) cart() Cart {
	return Cart{
		RestaurantID: f.restaurant,
		Lines:        []CartLine{{ItemID: f.biryani, Quantity: 2}, {ItemID: f.kebab, Quantity: 1}},
		Address:      Address{Text: "18 Park Street, Flat 3B", Lat: 22.5535, Lng: 88.3520},
		TipPaise:     2000,
	}
}

func wantErr(t *testing.T, err error, code string) *Error {
	t.Helper()
	var e *Error
	if !errors.As(err, &e) || e.Code != code {
		t.Fatalf("want %q, got %v", code, err)
	}
	return e
}

func TestOrderLifecycle(t *testing.T) {
	f := setup(t)
	ctx := context.Background()
	cid, _ := f.customer.UserID()

	q, err := f.svc.Quote(ctx, uuid.Nil, f.cart())
	if err != nil {
		t.Fatal(err)
	}
	if q.Bill.ItemsTotalPaise != 94000 || q.Bill.TipPaise != 2000 || q.EtaMinutes < 20 {
		t.Fatalf("unexpected quote %+v", q)
	}

	req := PlaceRequest{Cart: f.cart(), PaymentMethod: "cod", IdempotencyKey: "key-12345678"}
	o, err := f.svc.Place(ctx, cid, req)
	if err != nil {
		t.Fatal(err)
	}
	if o.Status != StatusPlaced || o.Bill.TotalPaise != q.Bill.TotalPaise || len(o.Items) != 2 || o.DeliveryOTP == "" || o.PickupOTP != "" {
		t.Fatalf("unexpected order %+v", o)
	}
	again, err := f.svc.Place(ctx, cid, req)
	if err != nil || again.ID != o.ID {
		t.Fatalf("retry with the same key must return the same order: %v %v", again, err)
	}

	// Other customers can't see it; the restaurant sees it without the address or delivery OTP.
	_, err = f.svc.Get(ctx, f.other, o.ID)
	wantErr(t, err, "not_found")
	board, err := f.svc.RestaurantBoard(ctx, f.owner, f.restaurant)
	if err != nil || len(board) != 1 || board[0].DeliveryAddress != "" || board[0].DeliveryOTP != "" || board[0].PickupOTP != "" {
		t.Fatalf("restaurant board wrong: %+v %v", board, err)
	}
	_, err = f.svc.RestaurantBoard(ctx, f.owner, uuid.New())
	wantErr(t, err, "forbidden")

	// Customer can't accept; restaurant accepts with a prep time.
	_, err = f.svc.Transition(ctx, f.customer, o.ID, Change{To: StatusAccepted, PrepMinutes: 15})
	wantErr(t, err, "invalid_transition")
	_, err = f.svc.Transition(ctx, f.owner, o.ID, Change{To: StatusAccepted, PrepMinutes: 2})
	wantErr(t, err, "invalid_request")
	if _, err := f.svc.Transition(ctx, f.owner, o.ID, Change{To: StatusAccepted, PrepMinutes: 15}); err != nil {
		t.Fatal(err)
	}
	// Kitchen started: the customer can no longer cancel.
	_, err = f.svc.Transition(ctx, f.customer, o.ID, Change{To: StatusCancelled, Reason: "changed my mind"})
	wantErr(t, err, "invalid_transition")

	// Handover needs a rider and the rider's pickup OTP.
	_, err = f.svc.Transition(ctx, f.owner, o.ID, Change{To: StatusPickedUp, OTP: "0000"})
	wantErr(t, err, "no_rider")
	if err := f.svc.AssignRider(ctx, o.ID, f.riderID); err != nil {
		t.Fatal(err)
	}
	wantErr(t, f.svc.AssignRider(ctx, o.ID, uuid.New()), "already_assigned")
	trips, err := f.svc.RiderTrips(ctx, f.riderID)
	if err != nil || len(trips) != 1 || trips[0].PickupOTP == "" || trips[0].DeliveryOTP != "" || trips[0].DeliveryAddress == "" {
		t.Fatalf("rider view wrong: %+v %v", trips, err)
	}
	if _, err := f.svc.Transition(ctx, f.owner, o.ID, Change{To: StatusReady}); err != nil {
		t.Fatal(err)
	}
	_, err = f.svc.Transition(ctx, f.owner, o.ID, Change{To: StatusPickedUp, OTP: "wrong"})
	wantErr(t, err, "wrong_otp")
	if _, err := f.svc.Transition(ctx, f.owner, o.ID, Change{To: StatusPickedUp, OTP: trips[0].PickupOTP}); err != nil {
		t.Fatal(err)
	}

	// Delivery needs the customer's OTP; COD becomes paid.
	_, err = f.svc.Transition(ctx, f.rider, o.ID, Change{To: StatusDelivered, OTP: "wrong"})
	wantErr(t, err, "wrong_otp")
	done, err := f.svc.Transition(ctx, f.rider, o.ID, Change{To: StatusDelivered, OTP: o.DeliveryOTP})
	if err != nil {
		t.Fatal(err)
	}
	if done.Status != StatusDelivered || done.PaymentStatus != "paid" || done.DeliveredAt == nil {
		t.Fatalf("not delivered: %+v", done)
	}
	full, err := f.svc.Get(ctx, f.customer, o.ID)
	if err != nil {
		t.Fatal(err)
	}
	want := []string{StatusPlaced, StatusAccepted, StatusAccepted, StatusReady, StatusPickedUp, StatusDelivered}
	if len(full.History) != len(want) {
		t.Fatalf("history %+v", full.History)
	}
	for i, h := range full.History {
		if h.Status != want[i] {
			t.Fatalf("history[%d] = %s, want %s", i, h.Status, want[i])
		}
	}

	var outboxRows int
	if err := f.svc.pool.QueryRow(ctx, `SELECT count(*) FROM orders.outbox WHERE key = $1`, o.ID.String()).Scan(&outboxRows); err != nil {
		t.Fatal(err)
	}
	if outboxRows != 6 { // placed + accepted + assigned + ready + picked_up + delivered
		t.Fatalf("want 6 outbox events, got %d", outboxRows)
	}

	mine, err := f.svc.ListMine(ctx, cid, nil)
	if err != nil || len(mine) != 1 || len(mine[0].Items) != 2 {
		t.Fatalf("history list wrong: %+v %v", mine, err)
	}
}

func TestCancelBeforeAcceptRefundsOnline(t *testing.T) {
	f := setup(t)
	ctx := context.Background()
	cid, _ := f.customer.UserID()
	o, err := f.svc.Place(ctx, cid, PlaceRequest{Cart: f.cart(), PaymentMethod: "online", IdempotencyKey: "key-cancel-1"})
	if err != nil {
		t.Fatal(err)
	}
	if o.PaymentStatus != "paid" {
		t.Fatalf("online order should be paid, got %s", o.PaymentStatus)
	}
	_, err = f.svc.Transition(ctx, f.customer, o.ID, Change{To: StatusCancelled})
	wantErr(t, err, "invalid_request") // reason required
	c, err := f.svc.Transition(ctx, f.customer, o.ID, Change{To: StatusCancelled, Reason: "ordered by mistake"})
	if err != nil {
		t.Fatal(err)
	}
	if c.Status != StatusCancelled || c.PaymentStatus != "refunded" || c.CancelReason != "ordered by mistake" {
		t.Fatalf("cancel wrong: %+v", c)
	}
}

func TestPlaceValidation(t *testing.T) {
	f := setup(t)
	ctx := context.Background()
	cid, _ := f.customer.UserID()
	base := func() PlaceRequest {
		return PlaceRequest{Cart: f.cart(), PaymentMethod: "cod", IdempotencyKey: uuid.NewString()}
	}

	r := base()
	r.Lines = nil
	_, err := f.svc.Place(ctx, cid, r)
	wantErr(t, err, "invalid_request")

	r = base()
	r.Address = Address{Text: "Far away", Lat: 22.80, Lng: 88.60}
	_, err = f.svc.Place(ctx, cid, r)
	wantErr(t, err, "not_serviceable")

	r = base()
	r.Lines = []CartLine{{ItemID: uuid.New(), Quantity: 1}}
	_, err = f.svc.Place(ctx, cid, r)
	wantErr(t, err, "item_unavailable")

	f.cat.pc.Restaurant.IsAcceptingOrders = false
	_, err = f.svc.Place(ctx, cid, base())
	wantErr(t, err, "restaurant_closed")
}

func TestSizesAndChoices(t *testing.T) {
	f := setup(t)
	ctx := context.Background()
	thali, full, half := uuid.New(), uuid.New(), uuid.New()
	f.cat.menu[thali] = fakeItem{Name: "Fish Thali", PricePaise: 22000, Available: true, Sizes: map[uuid.UUID]int64{full: 32000, half: 22000}}

	c := f.cart()
	c.Lines = []CartLine{{ItemID: thali, Quantity: 1}}
	_, err := f.svc.Quote(ctx, uuid.Nil, c)
	wantErr(t, err, "options_changed")

	// The same dish in two sizes is two lines; the same size twice is refused.
	c.Lines = []CartLine{{ItemID: thali, Quantity: 1, VariantID: &full}, {ItemID: thali, Quantity: 2, VariantID: &half}}
	q, err := f.svc.Quote(ctx, uuid.Nil, c)
	if err != nil {
		t.Fatal(err)
	}
	if q.Bill.ItemsTotalPaise != 32000+2*22000 || q.Lines[0].Options != "Full" || *q.Lines[0].VariantID != full {
		t.Fatalf("quote: %+v", q)
	}
	c.Lines = append(c.Lines, CartLine{ItemID: thali, Quantity: 1, VariantID: &full})
	_, err = f.svc.Quote(ctx, uuid.Nil, c)
	wantErr(t, err, "invalid_request")

	// The order keeps the choice.
	c.Lines = c.Lines[:1]
	o, err := f.svc.Place(ctx, uuid.MustParse(f.customer.Subject), PlaceRequest{Cart: c, PaymentMethod: "cod", IdempotencyKey: uuid.NewString()})
	if err != nil {
		t.Fatal(err)
	}
	if o.Items[0].Options != "Full" || o.Items[0].VariantID == nil || *o.Items[0].VariantID != full {
		t.Fatalf("order items: %+v", o.Items)
	}
}
