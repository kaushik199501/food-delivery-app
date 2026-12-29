package orders

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/kaushik199501/food-delivery-app/backend/internal/platform/auth"
	"github.com/kaushik199501/food-delivery-app/backend/internal/platform/httpx"
)

func (f *fixture) partyOn(t *testing.T, perDay int32) {
	t.Helper()
	if _, err := f.svc.SetPartySettings(context.Background(), f.owner, f.restaurant,
		PartySettings{Enabled: true, MinNoticeHours: 24, MaxPerDay: perDay, MinOrderPaise: 100000, Delivers: true}); err != nil {
		t.Fatal(err)
	}
}

func (f *fixture) ask(days int) PartyRequest {
	from, _ := partyDay(time.Now().AddDate(0, 0, days))
	return PartyRequest{RestaurantID: f.restaurant, EventAt: from.Add(19 * time.Hour), Guests: 40, Fulfilment: ByRestaurant,
		Address: &Address{Text: "Community hall, Salt Lake", Lat: 22.58, Lng: 88.41},
		Lines:   []PartyAsk{{ItemID: f.biryani, Quantity: 40}}, Note: "Less spicy please", IdempotencyKey: uuid.NewString()}
}

// quoted asks for a party and prices it: 40 biryanis at ₹300 and a counter for ₹2,000.
func (f *fixture) quoted(t *testing.T, customer uuid.UUID, days int) *Party {
	t.Helper()
	ctx := context.Background()
	p, err := f.svc.AskParty(ctx, customer, f.ask(days))
	if err != nil || p.Status != "requested" || p.Lines[0].UnitPricePaise != 34000 || p.DistanceM < 1000 {
		t.Fatalf("ask: %+v %v", p, err)
	}
	p, err = f.svc.QuoteParty(ctx, f.owner, p.ID, PartyAnswer{Note: "Plates included", Lines: []PartyLine{
		{ItemID: &f.biryani, Name: "Mutton Biryani", Quantity: 40, UnitPricePaise: 30000},
		{Name: "Phuchka counter", Quantity: 1, UnitPricePaise: 200000, IsVeg: true}}})
	if err != nil || p.Status != "quoted" || p.Pay != nil {
		t.Fatalf("quote: %+v %v", p, err)
	}
	p, err = f.svc.MyParty(ctx, customer, p.ID)
	if err != nil {
		t.Fatal(err)
	}
	b := p.Quote.Bill
	if b.ItemsTotalPaise != 1400000 || b.DeliveryFeePaise != 0 || b.FoodTaxPaise != 70000 || b.TotalPaise != b.ItemsTotalPaise+b.PlatformFeePaise+b.TaxPaise ||
		p.Pay == nil || p.Pay.RestPaise != b.TotalPaise || p.Pay.DepositPaise*4 < b.TotalPaise || p.Pay.DepositPaise%100 != 0 {
		t.Fatalf("bill %+v pay %+v", b, p.Pay)
	}
	return p
}

func (f *fixture) payParty(t *testing.T, customer, id uuid.UUID, part string) *Party {
	t.Helper()
	out, err := f.svc.PayParty(context.Background(), customer, id, PartyPayment{Part: part, Method: "online", ReturnURL: "fdcustomer://party"})
	if err != nil || out.CheckoutURL == "" {
		t.Fatalf("pay %s: %+v %v", part, out, err)
	}
	f.payAt(t, out.CheckoutURL)
	p, err := f.svc.CheckParty(context.Background(), customer, id)
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func (f *fixture) sql(t *testing.T, q string, args ...any) {
	t.Helper()
	if _, err := f.svc.pool.Exec(context.Background(), q, args...); err != nil {
		t.Fatal(err)
	}
}

func (f *fixture) events(t *testing.T, id uuid.UUID) string {
	t.Helper()
	var ev string
	if err := f.svc.pool.QueryRow(context.Background(), `SELECT string_agg(payload->>'event', ' ' ORDER BY id) FROM orders.outbox WHERE key = $1`, id.String()).Scan(&ev); err != nil {
		t.Fatal(err)
	}
	return ev
}

func TestPartyFromRequestToDoor(t *testing.T) {
	f := setup(t)
	ctx := context.Background()
	cust, customer := newCustomer()

	_, err := f.svc.AskParty(ctx, customer, f.ask(5))
	wantErr(t, err, "party_off")
	f.partyOn(t, 1)
	soon := f.ask(0)
	soon.EventAt = time.Now().Add(20 * time.Hour).Truncate(SlotLength)
	_, err = f.svc.AskParty(ctx, customer, soon)
	wantErr(t, err, "party_too_soon")
	_, err = f.svc.AskParty(ctx, customer, f.ask(200))
	wantErr(t, err, "party_too_far")
	few := f.ask(5)
	few.Guests = 3
	_, err = f.svc.AskParty(ctx, customer, few)
	wantErr(t, err, "invalid_request")

	small := f.ask(5)
	small.Lines[0].Quantity, small.Note = 2, ""
	_, err = f.svc.AskParty(ctx, customer, small)
	wantErr(t, err, "party_too_small")

	// A retry is the same request, and strangers see nothing.
	same := f.ask(5)
	one, err := f.svc.AskParty(ctx, customer, same)
	if err != nil {
		t.Fatal(err)
	}
	if two, err := f.svc.AskParty(ctx, customer, same); err != nil || two.ID != one.ID {
		t.Fatalf("retry %+v %v", two, err)
	}
	_, err = f.svc.MyParty(ctx, uuid.New(), one.ID)
	wantErr(t, err, "not_found")
	otherID := uuid.New()
	stranger := claims("restaurant", auth.Role{Name: auth.RoleRestaurantOwner, Scope: &otherID})
	_, err = f.svc.DeclineParty(ctx, stranger, one.ID, "not mine")
	wantErr(t, err, "not_found")
	if p, err := f.svc.DeclineParty(ctx, f.owner, one.ID, "Puja holidays"); err != nil || p.Status != "declined" {
		t.Fatalf("decline %+v %v", p, err)
	}

	// A change wish sends the quote back; paying needs a fresh one.
	p := f.quoted(t, customer, 5)
	if c, err := f.svc.AskPartyChange(ctx, customer, p.ID, "Could it be 45 people?", 45); err != nil || c.Status != "requested" || c.Guests != 45 || !strings.Contains(c.Note, "45 people") {
		t.Fatalf("change %+v %v", c, err)
	}
	_, err = f.svc.PayParty(ctx, customer, p.ID, PartyPayment{Part: "deposit", Method: "online", ReturnURL: "fdcustomer://party"})
	wantErr(t, err, "party_changed")
	if _, err = f.svc.QuoteParty(ctx, f.owner, p.ID, PartyAnswer{Lines: p.Quote.Lines}); err != nil {
		t.Fatal(err)
	}

	// The deposit holds the day: the next customer can't have it.
	rival := f.quoted(t, uuid.New(), 5)
	got := f.payParty(t, customer, p.ID, "deposit")
	if got.Status != "confirmed" || got.PaidPaise != got.Quote.DepositPaise || got.Pay.RestPaise != got.Quote.Bill.TotalPaise-got.PaidPaise {
		t.Fatalf("deposit %+v", got)
	}
	_, err = f.svc.AskParty(ctx, uuid.New(), f.ask(5))
	wantErr(t, err, "party_day_full")
	r, err := f.svc.q.GetParty(ctx, rival.ID)
	if err != nil {
		t.Fatal(err)
	}
	_, err = f.svc.PayParty(ctx, r.CustomerID, rival.ID, PartyPayment{Part: "deposit", Method: "online", ReturnURL: "fdcustomer://party"})
	wantErr(t, err, "party_day_full")
	_, err = f.svc.QuoteParty(ctx, f.owner, p.ID, PartyAnswer{Lines: p.Quote.Lines})
	wantErr(t, err, "party_changed")

	// The rest, then the kitchen gets a normal accepted order three hours before.
	if got = f.payParty(t, customer, p.ID, "rest"); got.Status != "paid" || got.PaidPaise != got.Quote.Bill.TotalPaise {
		t.Fatalf("rest %+v", got)
	}
	if err := f.svc.TidyParties(ctx); err != nil {
		t.Fatal(err)
	}
	if got, _ = f.svc.MyParty(ctx, customer, p.ID); got.Status != "paid" {
		t.Fatalf("started %s days early", got.Status)
	}
	f.sql(t, `UPDATE orders.parties SET event_at = now() + interval '2 hours' WHERE id = $1`, p.ID)
	for range 2 {
		if err := f.svc.TidyParties(ctx); err != nil {
			t.Fatal(err)
		}
	}
	got, err = f.svc.MyParty(ctx, customer, p.ID)
	if err != nil || got.Status != "started" || got.OrderID == nil {
		t.Fatalf("start %+v %v", got, err)
	}
	o, err := f.svc.Get(ctx, cust, *got.OrderID)
	if err != nil || o.Status != StatusAccepted || o.CanCancel || o.PartyID == nil || len(o.Items) != 2 || o.Items[0].Quantity != 40 || o.Bill.TotalPaise != got.Quote.Bill.TotalPaise ||
		o.PaymentStatus != "paid" || !o.ArriveBy.Equal(got.EventAt) {
		t.Fatalf("order %+v %v", o, err)
	}
	board, err := f.svc.Get(ctx, f.owner, o.ID)
	if err != nil || board.DeliveryAddress != "Community hall, Salt Lake" {
		t.Fatalf("the restaurant needs the address: %+v %v", board, err)
	}
	if _, err := f.svc.Transition(ctx, f.owner, o.ID, Change{To: StatusReady}); err != nil {
		t.Fatal(err)
	}
	_, err = f.svc.Transition(ctx, f.owner, o.ID, Change{To: StatusPickedUp, OTP: "x"})
	wantErr(t, err, "wrong_otp")
	if d, err := f.svc.Transition(ctx, f.owner, o.ID, Change{To: StatusPickedUp, OTP: o.DeliveryOTP}); err != nil || d.Status != StatusDelivered {
		t.Fatalf("handover %+v %v", d, err)
	}
	if ev := f.events(t, p.ID); ev != "quoted quoted deposit balance started" {
		t.Fatalf("events %q", ev)
	}
}

func TestPartyMoneyBack(t *testing.T) {
	f := setup(t)
	ctx := context.Background()
	f.partyOn(t, 20)
	_, customer := newCustomer()
	refunds := func(id uuid.UUID) (n int, paise int64) {
		t.Helper()
		if err := f.svc.pool.QueryRow(ctx, `SELECT count(*), coalesce(sum(amount_paise), 0) FROM payments.refunds WHERE order_id = $1`, id).Scan(&n, &paise); err != nil {
			t.Fatal(err)
		}
		return n, paise
	}

	// In good time: all of it, from both payments, once.
	p := f.quoted(t, customer, 6)
	f.payParty(t, customer, p.ID, "deposit")
	p = f.payParty(t, customer, p.ID, "rest")
	for range 2 {
		if c, err := f.svc.CancelMyParty(ctx, customer, p.ID, ""); err != nil || c.Status != "cancelled" || c.RefundPaise != p.PaidPaise {
			t.Fatalf("cancel %+v %v", c, err)
		}
	}
	if n, paise := refunds(p.ID); n != 2 || paise != p.PaidPaise {
		t.Fatalf("%d refunds of %d", n, paise)
	}

	// Late: the deposit stays with the restaurant, even when all was paid at once.
	p = f.quoted(t, customer, 6)
	p = f.payParty(t, customer, p.ID, "rest")
	if p.Status != "paid" {
		t.Fatalf("paid at once: %+v", p)
	}
	f.sql(t, `UPDATE orders.parties SET free_cancel_until = now() WHERE id = $1`, p.ID)
	if p, _ = f.svc.MyParty(ctx, customer, p.ID); p.CancelRefundPaise != p.PaidPaise-p.Quote.DepositPaise {
		t.Fatalf("late refund %+v", p)
	}
	if c, err := f.svc.CancelMyParty(ctx, customer, p.ID, "wallet"); err != nil || c.RefundPaise != p.CancelRefundPaise {
		t.Fatalf("late cancel %+v %v", c, err)
	}
	if bal, _ := f.pay.Balance(ctx, customer); bal != p.CancelRefundPaise {
		t.Fatalf("wallet %d", bal)
	}
	if ev := f.events(t, p.ID); ev != "quoted deposit deposit_refunded kept" {
		t.Fatalf("events %q", ev)
	}

	// The restaurant calls it off late: everything goes back.
	p = f.quoted(t, customer, 6)
	p = f.payParty(t, customer, p.ID, "deposit")
	f.sql(t, `UPDATE orders.parties SET free_cancel_until = now() WHERE id = $1`, p.ID)
	if c, err := f.svc.CancelRestaurantParty(ctx, f.owner, p.ID, "The kitchen flooded"); err != nil || c.RefundPaise != p.PaidPaise {
		t.Fatalf("call off %+v %v", c, err)
	}

	// The rest isn't paid: a reminder, then the booking ends and the deposit is kept.
	p = f.quoted(t, customer, 6)
	p = f.payParty(t, customer, p.ID, "deposit")
	f.sql(t, `UPDATE orders.parties SET balance_due_at = now() + interval '20 hours', free_cancel_until = now() WHERE id = $1`, p.ID)
	for range 2 {
		if err := f.svc.TidyParties(ctx); err != nil {
			t.Fatal(err)
		}
	}
	f.sql(t, `UPDATE orders.parties SET balance_due_at = now() WHERE id = $1`, p.ID)
	if err := f.svc.TidyParties(ctx); err != nil {
		t.Fatal(err)
	}
	if p, _ = f.svc.MyParty(ctx, customer, p.ID); p.Status != "cancelled" || p.ClosedBy != "unpaid" || p.RefundPaise != 0 {
		t.Fatalf("unpaid %+v", p)
	}
	if ev := f.events(t, p.ID); ev != "quoted deposit due kept cancelled" {
		t.Fatalf("events %q", ev)
	}

	// Money that arrives for a price that changed goes straight back.
	p = f.quoted(t, customer, 6)
	co, err := f.svc.PayParty(ctx, customer, p.ID, PartyPayment{Part: "deposit", Method: "online", ReturnURL: "fdcustomer://party"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.svc.QuoteParty(ctx, f.owner, p.ID, PartyAnswer{Lines: []PartyLine{{Name: "Biryani", Quantity: 40, UnitPricePaise: 90000}}}); err != nil {
		t.Fatal(err)
	}
	f.payAt(t, co.CheckoutURL)
	if p, _ = f.svc.CheckParty(ctx, customer, p.ID); p.Status != "quoted" || p.PaidPaise != 0 {
		t.Fatalf("old price %+v", p)
	}
	if n, _ := refunds(p.ID); n != 1 {
		t.Fatalf("%d refunds", n)
	}

	// Close to the day it's all or nothing; from the wallet at once.
	f.sql(t, `UPDATE orders.parties SET balance_due_at = now() + interval '1 hour' WHERE id = $1`, p.ID)
	_, err = f.svc.PayParty(ctx, customer, p.ID, PartyPayment{Part: "deposit", Method: "wallet"})
	wantErr(t, err, "party_pay_all")
	_, err = f.svc.PayParty(ctx, customer, p.ID, PartyPayment{Part: "rest", Method: "wallet"})
	wantErr(t, err, "wallet_low")

	// Quotes nobody takes and requests nobody answers end by themselves.
	f.sql(t, `UPDATE orders.parties SET quote_expires_at = now() WHERE id = $1`, p.ID)
	q, err := f.svc.AskParty(ctx, customer, f.ask(8))
	if err != nil {
		t.Fatal(err)
	}
	f.sql(t, `UPDATE orders.parties SET reply_by = now() WHERE id = $1`, q.ID)
	if err := f.svc.TidyParties(ctx); err != nil {
		t.Fatal(err)
	}
	if ev := f.events(t, q.ID); ev != "unanswered" {
		t.Fatalf("events %q", ev)
	}

	// Lists, and an account with a party open can't be deleted.
	if open, err := f.svc.RestaurantParties(ctx, f.owner, f.restaurant, false); err != nil || len(open) != 0 {
		t.Fatalf("open %d %v", len(open), err)
	}
	if past, err := f.svc.RestaurantParties(ctx, f.owner, f.restaurant, true); err != nil || len(past) != 6 {
		t.Fatalf("past %d %v", len(past), err)
	}
	if a, err := f.svc.AdminParties(ctx, "cancelled", httpx.Page{Limit: 2}); err != nil || len(a.Parties) != 2 || !a.HasMore {
		t.Fatalf("admin %+v %v", a, err)
	}
	last, err := f.svc.AskParty(ctx, customer, f.ask(8))
	if err != nil {
		t.Fatal(err)
	}
	if open, _, err := f.svc.Standing(ctx, customer); err != nil || open != 1 {
		t.Fatalf("standing %d %v", open, err)
	}
	if err := pgx.BeginFunc(ctx, f.svc.pool, func(tx pgx.Tx) error { return f.svc.Erase(ctx, tx, customer) }); err != nil {
		t.Fatal(err)
	}
	if e, err := f.svc.q.GetParty(ctx, last.ID); err != nil || e.Address != "" || e.Note != "" {
		t.Fatalf("erased %+v %v", e, err)
	}
}
