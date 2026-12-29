package orders

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/kaushik199501/food-delivery-app/backend/internal/platform/httpx"
	"github.com/kaushik199501/food-delivery-app/backend/internal/platform/people"
)

type fakePeople map[uuid.UUID]bool

func (f fakePeople) Look(_ context.Context, ids []uuid.UUID) (map[uuid.UUID]people.Person, error) {
	out := map[uuid.UUID]people.Person{}
	for _, id := range ids {
		out[id] = people.Person{ID: id, Name: "Test", Phone: "+919830000001", Status: "active"}
		if f[id] {
			out[id] = people.Person{ID: id, Name: "Test", Phone: "+919830000001", Status: "disabled"}
		}
	}
	return out, nil
}

func (f fakePeople) SetBlocked(_ context.Context, id uuid.UUID, blocked bool) error {
	f[id] = blocked
	return nil
}

func TestCouponsPerPhone(t *testing.T) {
	f := setup(t)
	plain := context.Background()
	phone := WithDevice(plain, "phone-0000000000000001")
	other := WithDevice(plain, "phone-0000000000000002")
	if WithDevice(plain, "x") != plain {
		t.Fatal("took an odd id")
	}
	if _, err := f.svc.CreateCoupon(plain, CouponInput{Code: "WELCOME", Title: "₹50 off your first order", Kind: "flat", Value: 5000, MinOrderPaise: 5000,
		FundedBy: "platform", FirstOrderOnly: true, IsPublic: true, IsActive: true}, uuid.New()); err != nil {
		t.Fatal(err)
	}
	try := func(ctx context.Context, id uuid.UUID) string {
		t.Helper()
		c := f.cart()
		c.CouponCode = "WELCOME"
		q, err := f.svc.Quote(ctx, id, c)
		if err != nil {
			t.Fatal(err)
		}
		return q.Coupon.Problem
	}
	place := func(ctx context.Context, id uuid.UUID) error {
		c := f.cart()
		c.CouponCode = "WELCOME"
		_, err := f.svc.Place(ctx, id, PlaceRequest{Cart: c, PaymentMethod: "cod", IdempotencyKey: uuid.NewString()})
		return err
	}
	_, a := newCustomer()
	_, b := newCustomer()
	if err := place(phone, a); err != nil {
		t.Fatal(err)
	}
	if p := try(phone, a); p != CouponFirstOrder {
		t.Fatalf("own second order: %q", p)
	}
	if p := try(phone, b); p != CouponUsedHere {
		t.Fatalf("second account on the phone: %q", p)
	}
	wantErr(t, place(phone, b), "coupon_invalid")
	c := f.cart()
	if q, err := f.svc.Quote(phone, b, c); err != nil || len(q.Offers) != 0 {
		t.Fatalf("still offered: %+v %v", q.Offers, err)
	}
	if p := try(other, b); p != "" {
		t.Fatalf("their own phone: %q", p)
	}
	if p := try(plain, b); p != "" {
		t.Fatalf("an app that sends no id: %q", p)
	}
	r := DefaultRiskRules()
	r.PhoneCheck = false
	if err := f.svc.risk.Put(plain, r, uuid.New()); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _, _ = f.svc.pool.Exec(plain, `DELETE FROM orders.settings WHERE key = 'risk'`) })
	if p := try(phone, b); p != "" {
		t.Fatalf("check switched off: %q", p)
	}
}

func TestInviteOnOnePhone(t *testing.T) {
	f := setup(t)
	ctx := WithDevice(context.Background(), "phone-0000000000000001")
	if _, err := f.svc.pool.Exec(ctx, `TRUNCATE orders.referrals, orders.referral_codes`); err != nil {
		t.Fatal(err)
	}
	place := func(id uuid.UUID, address string) {
		t.Helper()
		c := f.cart()
		c.Address.Text = address
		v, err := f.svc.Place(ctx, id, PlaceRequest{Cart: c, PaymentMethod: "cod", IdempotencyKey: uuid.NewString()})
		if err != nil {
			t.Fatal(err)
		}
		f.deliver(t, v.ID)
	}
	_, a := newCustomer()
	friend, b := newCustomer()
	place(a, "18 Park Street")
	page, err := f.svc.Referral(ctx, a)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.svc.UseReferral(ctx, b, page.Code); err != nil {
		t.Fatal(err)
	}
	place(b, "7 Lake Road")
	var why string
	if err := f.svc.pool.QueryRow(ctx, `SELECT refused_for FROM orders.referrals WHERE friend_id = $1`, b).Scan(&why); err != nil || why != "same_phone" || f.balance(t, friend) != 0 {
		t.Fatalf("refused for %q, %v", why, err)
	}
}

func TestRiskQueue(t *testing.T) {
	f := setup(t)
	plain := context.Background()
	who := fakePeople{}
	f.svc.SetPeople(who)
	by := uuid.New()
	now := time.Now()
	find := func() int {
		t.Helper()
		n, err := f.svc.FindRisk(plain, now)
		if err != nil {
			t.Fatal(err)
		}
		return n
	}
	queue := func(status, kind string) []RiskCase {
		t.Helper()
		got, _, err := f.svc.RiskCases(plain, status, kind, httpx.Page{Limit: 25})
		if err != nil {
			t.Fatal(err)
		}
		return got
	}
	join := func(device string) uuid.UUID {
		t.Helper()
		_, id := newCustomer()
		if _, err := f.svc.Place(WithDevice(plain, device), id, PlaceRequest{Cart: f.cart(), PaymentMethod: "cod", IdempotencyKey: uuid.NewString()}); err != nil {
			t.Fatal(err)
		}
		return id
	}

	// Three accounts on one phone; two on another is a family.
	const phone = "phone-0000000000000001"
	join("phone-0000000000000002")
	join("phone-0000000000000002")
	first := join(phone)
	join(phone)
	join(phone)
	if find() != 1 || find() != 0 {
		t.Fatal("want one case, once")
	}
	got := queue("open", "shared_phone")
	if len(got) != 1 || len(got[0].Accounts) != 3 || got[0].Accounts[0].State != "ok" || got[0].Accounts[0].Name != "Test" {
		t.Fatalf("queue: %+v", got)
	}
	// Closed stays closed until a fourth account turns up.
	if err := f.svc.CloseRiskCase(plain, got[0].ID, "A shop's phone", by); err != nil {
		t.Fatal(err)
	}
	wantErr(t, f.svc.CloseRiskCase(plain, got[0].ID, "", by), "already_closed")
	if find() != 0 {
		t.Fatal("opened again for nothing")
	}
	join(phone)
	if find() != 1 || len(queue("open", "")[0].Accounts) != 4 {
		t.Fatal("a fourth account should open it again")
	}

	// Limit: no coupons. Block: no orders, and identity is told. Clear: all back.
	if err := f.svc.SetRiskState(plain, first, RiskLimited, "", by); err == nil {
		t.Fatal("no reason given")
	}
	wantErr(t, f.svc.SetRiskState(plain, uuid.New(), RiskBlocked, "x", by), "not_found")
	if err := f.svc.SetRiskState(plain, first, RiskLimited, "Same person", by); err != nil {
		t.Fatal(err)
	}
	if _, err := f.svc.CreateCoupon(plain, CouponInput{Code: "ANY50", Title: "₹50 off", Kind: "flat", Value: 5000, MinOrderPaise: 5000,
		FundedBy: "platform", IsPublic: true, IsActive: true}, by); err != nil {
		t.Fatal(err)
	}
	c := f.cart()
	c.CouponCode = "ANY50"
	if q, err := f.svc.Quote(plain, first, c); err != nil || q.Coupon.Problem != CouponNotAllowed {
		t.Fatalf("limited: %+v %v", q, err)
	}
	if why, err := f.svc.needsPerson(plain, first); err != nil || why == "" {
		t.Fatalf("refunds of a limited account: %q %v", why, err)
	}
	if err := f.svc.SetRiskState(plain, first, RiskBlocked, "Same person", by); err != nil || !who[first] {
		t.Fatalf("block: %v", err)
	}
	_, err := f.svc.Place(plain, first, PlaceRequest{Cart: f.cart(), PaymentMethod: "cod", IdempotencyKey: uuid.NewString()})
	wantErr(t, err, "account_disabled")
	if list, _, err := f.svc.RiskAccounts(plain, httpx.Page{Limit: 25}); err != nil || len(list) != 1 || list[0].State != RiskBlocked || list[0].Note != "Same person" {
		t.Fatalf("decided: %+v %v", list, err)
	}
	if err := f.svc.SetRiskState(plain, first, "ok", "", by); err != nil || who[first] {
		t.Fatalf("unblock: %v", err)
	}
	if q, err := f.svc.Quote(plain, first, c); err != nil || !q.Coupon.Applied {
		t.Fatalf("cleared: %+v %v", q, err)
	}
}

func TestRefundHabits(t *testing.T) {
	f := setup(t)
	ctx := context.Background()
	id, _ := f.customer.UserID()
	refunded := func() {
		t.Helper()
		o := f.delivered(t, ctx)
		if _, err := f.svc.pool.Exec(ctx, `INSERT INTO orders.tickets (order_id, order_code, customer_id, restaurant_id, issue, claimed_paise, status, refund_paise, resolved_at)
			VALUES ($1, $2, $3, $4, 'missing_items', 10000, 'resolved', 10000, now())`, o.ID, o.Code, id, f.restaurant); err != nil {
			t.Fatal(err)
		}
	}
	refunded()
	refunded()
	if n, err := f.svc.FindRisk(ctx, time.Now()); err != nil || n != 0 {
		t.Fatalf("two is bad luck: %d %v", n, err)
	}
	refunded()
	if n, err := f.svc.FindRisk(ctx, time.Now()); err != nil || n != 1 {
		t.Fatalf("three of three: %d %v", n, err)
	}
	if why, err := f.svc.needsPerson(ctx, id); err != nil || why == "" {
		t.Fatalf("a person should decide: %q %v", why, err)
	}
	// A regular with the same three refunds among many orders isn't flagged.
	if _, err := f.svc.pool.Exec(ctx, `TRUNCATE orders.risk_cases`); err != nil {
		t.Fatal(err)
	}
	for range 6 {
		f.delivered(t, ctx)
	}
	if n, err := f.svc.FindRisk(ctx, time.Now()); err != nil || n != 0 {
		t.Fatalf("three of nine: %d %v", n, err)
	}
}

func TestCouponDoors(t *testing.T) {
	f := setup(t)
	ctx := context.Background()
	if _, err := f.svc.CreateCoupon(ctx, CouponInput{Code: "WELCOME", Title: "₹50 off your first order", Kind: "flat", Value: 5000, MinOrderPaise: 5000,
		FundedBy: "platform", FirstOrderOnly: true, IsPublic: true, IsActive: true}, uuid.New()); err != nil {
		t.Fatal(err)
	}
	for _, a := range []string{"18 Park Street, Flat 3B", "18, park street flat 3b", "18 Park Street Flat-3B", "18 Park Street, Flat 4A"} {
		_, id := newCustomer()
		c := f.cart()
		c.CouponCode, c.Address.Text = "WELCOME", a
		if _, err := f.svc.Place(ctx, id, PlaceRequest{Cart: c, PaymentMethod: "cod", IdempotencyKey: uuid.NewString()}); err != nil {
			t.Fatal(err)
		}
	}
	if n, err := f.svc.FindRisk(ctx, time.Now()); err != nil || n != 1 {
		t.Fatalf("one door: %d %v", n, err)
	}
	got, _, err := f.svc.RiskCases(ctx, "open", "coupon_door", httpx.Page{Limit: 5})
	if err != nil || len(got) != 1 || len(got[0].Accounts) != 3 {
		t.Fatalf("cases: %+v %v", got, err)
	}
}
