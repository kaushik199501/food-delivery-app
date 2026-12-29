package orders

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"

	"github.com/kaushik199501/food-delivery-app/backend/internal/payments"
)

func (f *fixture) plan(t *testing.T) *AdminPlan {
	t.Helper()
	if _, err := f.svc.pool.Exec(context.Background(), `TRUNCATE orders.member_plans CASCADE`); err != nil {
		t.Fatal(err)
	}
	p, err := f.svc.SavePlan(context.Background(), nil, PlanInput{Name: "Gold", PricePaise: 14900, Days: 30, RefundDays: 7, IsActive: true,
		Benefits: Benefits{FreeDelivery: true, FreeDeliveryMinPaise: 19900, DiscountBps: 1000, DiscountMaxPaise: 5000}}, uuid.New())
	if err != nil {
		t.Fatal(err)
	}
	return p
}

// payAt goes through the test gateway's page.
func (f *fixture) payAt(t *testing.T, checkoutURL string) {
	t.Helper()
	r := chi.NewRouter()
	f.sim.Routes(r)
	req := httptest.NewRequest("POST", checkoutURL, strings.NewReader(url.Values{"method": {payments.MethodUPI}, "outcome": {"pay"}}.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	res := httptest.NewRecorder()
	r.ServeHTTP(res, req)
	if res.Code != http.StatusSeeOther && !strings.Contains(res.Body.String(), "Payment successful") {
		t.Fatalf("pay: %d %s", res.Code, res.Body.String())
	}
}

func TestMembership(t *testing.T) {
	f := setup(t)
	ctx := context.Background()
	cid, _ := f.customer.UserID()
	plan := f.plan(t)

	// Not a member: the cart shows what joining would save.
	before, err := f.svc.Quote(ctx, cid, f.cart())
	if err != nil {
		t.Fatal(err)
	}
	if before.Member != nil || before.MemberOffer == nil || before.MemberOffer.PlanID != plan.ID || before.MemberOffer.SavingPaise <= 0 {
		t.Fatalf("offer: %+v %+v", before.Member, before.MemberOffer)
	}

	join := JoinRequest{PlanID: plan.ID, PricePaise: 14900, Method: "online", IdempotencyKey: uuid.NewString(), ReturnURL: "fdcustomer://membership"}
	bad := join
	bad.PricePaise = 9900
	_, err = f.svc.Join(ctx, cid, bad)
	wantErr(t, err, "plan_changed")
	bad = join
	bad.Method, bad.IdempotencyKey = "wallet", uuid.NewString()
	_, err = f.svc.Join(ctx, cid, bad)
	wantErr(t, err, "wallet_low")

	j, err := f.svc.Join(ctx, cid, join)
	if err != nil || j.Status != "pending" || j.CheckoutURL == "" || j.Membership.Current != nil {
		t.Fatalf("join: %+v %v", j, err)
	}
	// Trying again opens a second payment for the same purchase.
	again, err := f.svc.Join(ctx, cid, join)
	if err != nil || again.ID != j.ID || again.CheckoutURL == j.CheckoutURL {
		t.Fatalf("again: %+v %v", again, err)
	}
	f.payAt(t, again.CheckoutURL)
	got, err := f.svc.CheckMembership(ctx, cid, j.ID)
	if err != nil || got.Status != "active" || got.Membership.Current == nil || got.Membership.Current.RefundUntil == nil {
		t.Fatalf("paid: %+v %v", got, err)
	}
	other, _ := f.other.UserID()
	_, err = f.svc.CheckMembership(ctx, other, j.ID)
	wantErr(t, err, "not_found")

	// Paying the first page too: the money goes back.
	f.payAt(t, j.CheckoutURL)
	var refunds int
	if err := f.svc.pool.QueryRow(ctx, `SELECT count(*) FROM payments.refunds WHERE order_id = $1 AND kind = 'membership' AND destination = 'source'`, j.ID).Scan(&refunds); err != nil || refunds != 1 {
		t.Fatalf("double payment refunds: %d %v", refunds, err)
	}

	// The cart now has the benefits, and the order keeps them.
	q, err := f.svc.Quote(ctx, cid, f.cart())
	if err != nil {
		t.Fatal(err)
	}
	want := int64(5000) + q.Bill.DeliveryFeePaise
	if q.Member == nil || q.MemberOffer != nil || q.Bill.MemberSavingPaise != want || before.Bill.TotalPaise-q.Bill.TotalPaise != before.MemberOffer.SavingPaise {
		t.Fatalf("member quote: %+v (offer said %+v)", q.Bill, before.MemberOffer)
	}
	o, err := f.svc.Place(ctx, cid, PlaceRequest{Cart: f.cart(), PaymentMethod: "cod", IdempotencyKey: uuid.NewString()})
	if err != nil || o.Bill.MemberSavingPaise != want {
		t.Fatalf("placed: %+v %v", o, err)
	}
	ms, _ := f.svc.Membership(ctx, cid)
	if ms.Current.Orders != 1 || ms.Current.SavedPaise != want || ms.Current.RefundUntil != nil {
		t.Fatalf("savings: %+v", ms.Current)
	}
	_, err = f.svc.CancelMembership(ctx, cid, j.ID, "")
	wantErr(t, err, "not_refundable")

	// Renewing early from the wallet: starts when this one ends, once.
	f.topUp(t, cid, 40000)
	renew := JoinRequest{PlanID: plan.ID, PricePaise: 14900, Method: "wallet", IdempotencyKey: uuid.NewString()}
	r, err := f.svc.Join(ctx, cid, renew)
	if err != nil || r.Status != "active" || r.Membership.Next == nil || !r.Membership.Next.StartsAt.Equal(r.Membership.Current.EndsAt) {
		t.Fatalf("renewal: %+v %v", r, err)
	}
	if r, err = f.svc.Join(ctx, cid, renew); err != nil || r.Membership.Next == nil {
		t.Fatalf("a retry: %+v %v", r, err)
	}
	if bal, _ := f.pay.Balance(ctx, cid); bal != 40000-14900 {
		t.Fatalf("a retry charged again: %d", bal)
	}
	renew.IdempotencyKey = uuid.NewString()
	_, err = f.svc.Join(ctx, cid, renew)
	wantErr(t, err, "already_renewed")

	// The unused renewal can be cancelled, twice without paying back twice.
	for range 2 {
		if ms, err = f.svc.CancelMembership(ctx, cid, r.ID, payments.ToSource); err != nil || ms.Next != nil || ms.Current == nil {
			t.Fatalf("cancel renewal: %+v %v", ms, err)
		}
	}
	if bal, _ := f.pay.Balance(ctx, cid); bal != 40000 {
		t.Fatalf("refund: %d", bal)
	}
	if got := f.outboxTopics(t, r.ID); len(got) != 2 || got[0] != TopicPurchase || got[1] != TopicPurchase {
		t.Fatalf("events: %v", got)
	}

	// A reminder once, near the end.
	if n, err := f.svc.RemindEnding(ctx); err != nil || n != 0 {
		t.Fatalf("reminded a month early: %d %v", n, err)
	}
	if _, err := f.svc.pool.Exec(ctx, `UPDATE orders.memberships SET ends_at = now() + interval '2 days' WHERE id = $1`, j.ID); err != nil {
		t.Fatal(err)
	}
	for _, want := range []int{1, 0} {
		if n, err := f.svc.RemindEnding(ctx); err != nil || n != want {
			t.Fatalf("reminders: %d %v, want %d", n, err, want)
		}
	}
	// Over: no benefits, and the cart offers the plan again.
	if _, err := f.svc.pool.Exec(ctx, `UPDATE orders.memberships SET starts_at = now() - interval '9 days', ends_at = now() - interval '1 minute' WHERE id = $1`, j.ID); err != nil {
		t.Fatal(err)
	}
	if q, _ = f.svc.Quote(ctx, cid, f.cart()); q.Member != nil || q.Bill.MemberSavingPaise != 0 || q.MemberOffer == nil {
		t.Fatalf("after the end: %+v", q)
	}
}

func TestMembershipRefundToSource(t *testing.T) {
	f := setup(t)
	ctx := context.Background()
	cid, _ := f.customer.UserID()
	plan := f.plan(t)
	j, err := f.svc.Join(ctx, cid, JoinRequest{PlanID: plan.ID, PricePaise: 14900, Method: "online", IdempotencyKey: uuid.NewString()})
	if err != nil {
		t.Fatal(err)
	}
	f.payAt(t, j.CheckoutURL)
	// Somebody else can't cancel it.
	other, _ := f.other.UserID()
	_, err = f.svc.CancelMembership(ctx, other, j.ID, "")
	wantErr(t, err, "not_found")
	if ms, err := f.svc.CancelMembership(ctx, cid, j.ID, ""); err != nil || ms.Current != nil {
		t.Fatalf("cancel: %+v %v", ms, err)
	}
	if n, err := f.pay.SendRefunds(ctx); err != nil || n != 1 {
		t.Fatalf("refund to source: %d %v", n, err)
	}
	// Plans no longer sold can't be bought.
	in := PlanInput{Name: plan.Name, PricePaise: plan.PricePaise, Days: plan.Days, Benefits: plan.Benefits, RefundDays: 7}
	if _, err := f.svc.SavePlan(ctx, &plan.ID, in, uuid.Nil); err != nil {
		t.Fatal(err)
	}
	_, err = f.svc.Join(ctx, cid, JoinRequest{PlanID: plan.ID, PricePaise: 14900, Method: "online", IdempotencyKey: uuid.NewString()})
	wantErr(t, err, "plan_not_found")
	in.FreeDelivery, in.DiscountBps, in.Days = false, 0, 0
	_, err = f.svc.SavePlan(ctx, &plan.ID, in, uuid.Nil)
	if e := wantErr(t, err, "invalid_request"); e.Fields["days"] == "" || e.Fields["discount_bps"] == "" {
		t.Fatalf("fields: %v", e.Fields)
	}
}

func TestRefundUntil(t *testing.T) {
	f := setup(t)
	plan := f.plan(t)
	cid, _ := f.customer.UserID()
	f.topUp(t, cid, 14900)
	j, err := f.svc.Join(context.Background(), cid, JoinRequest{PlanID: plan.ID, PricePaise: 14900, Method: "wallet", IdempotencyKey: uuid.NewString()})
	if err != nil {
		t.Fatal(err)
	}
	if left := time.Until(*j.Membership.Current.RefundUntil); left < 6*24*time.Hour || left > 7*24*time.Hour {
		t.Fatalf("refund window %s", left)
	}
	if _, err := f.svc.pool.Exec(context.Background(), `UPDATE orders.memberships SET starts_at = now() - interval '8 days', paid_at = now() - interval '8 days'`); err != nil {
		t.Fatal(err)
	}
	_, err = f.svc.CancelMembership(context.Background(), cid, j.ID, "")
	wantErr(t, err, "not_refundable")
}
