package orders

import (
	"context"
	"testing"

	"github.com/google/uuid"

	"github.com/kaushik199501/food-delivery-app/backend/internal/platform/auth"
	"github.com/kaushik199501/food-delivery-app/backend/internal/platform/httpx"
)

// orderTo places a cash order to an address and walks it to the customer's door.
func (f *fixture) orderTo(t *testing.T, c *auth.Claims, address string, change func(*Cart)) *OrderView {
	t.Helper()
	ctx := context.Background()
	cid, _ := c.UserID()
	cart := f.cart()
	cart.Address.Text = address
	if change != nil {
		change(&cart)
	}
	v, err := f.svc.Place(ctx, cid, PlaceRequest{Cart: cart, PaymentMethod: "cod", IdempotencyKey: uuid.NewString()})
	if err != nil {
		t.Fatal(err)
	}
	f.deliver(t, v.ID)
	return v
}

func (f *fixture) deliver(t *testing.T, id uuid.UUID) {
	t.Helper()
	ctx := context.Background()
	admin := claims("customer", auth.Role{Name: auth.RoleAdmin})
	if _, err := f.svc.pool.Exec(ctx, `UPDATE orders.orders SET rider_id = $2, status = CASE WHEN fulfilment = 'pickup' THEN 'ready' ELSE 'picked_up' END WHERE id = $1`, id, f.riderID); err != nil {
		t.Fatal(err)
	}
	var otp string
	if err := f.svc.pool.QueryRow(ctx, `SELECT delivery_otp FROM orders.orders WHERE id = $1`, id).Scan(&otp); err != nil {
		t.Fatal(err)
	}
	for _, by := range []*auth.Claims{f.rider, f.owner, admin} {
		if _, err := f.svc.Transition(ctx, by, id, Change{To: StatusDelivered, OTP: otp}); err == nil {
			return
		}
	}
	t.Fatal("could not deliver")
}

func (f *fixture) balance(t *testing.T, c *auth.Claims) int64 {
	t.Helper()
	id, _ := c.UserID()
	b, err := f.pay.Balance(context.Background(), id)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func newCustomer() (*auth.Claims, uuid.UUID) {
	c := claims("customer", auth.Role{Name: auth.RoleCustomer})
	id, _ := c.UserID()
	return c, id
}

func TestReferral(t *testing.T) {
	f := setup(t)
	ctx := context.Background()
	if _, err := f.svc.pool.Exec(ctx, `TRUNCATE orders.referrals, orders.referral_codes`); err != nil {
		t.Fatal(err)
	}
	rules := ReferralRules{Enabled: true, FriendPaise: 7500, ReferrerPaise: 5000, MinOrderPaise: 30000, ValidDays: 30, MonthlyLimit: 1}
	if _, err := f.svc.SetReferralRules(ctx, rules, uuid.New()); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _, _ = f.svc.pool.Exec(ctx, `DELETE FROM orders.settings WHERE key = 'referral'`) })
	_, err := f.svc.SetReferralRules(ctx, ReferralRules{Enabled: true, ValidDays: 3, MonthlyLimit: 1}, uuid.New())
	wantErr(t, err, "invalid_request")

	alice, aliceID := newCustomer()
	f.orderTo(t, alice, "18 Park Street, Flat 3B", nil)
	page, err := f.svc.Referral(ctx, aliceID)
	if err != nil || len(page.Code) != 7 || page.CanUseCode {
		t.Fatalf("page: %+v %v", page, err)
	}
	if again, _ := f.svc.Referral(ctx, aliceID); again.Code != page.Code {
		t.Fatal("the code changed")
	}

	// Who can't use it.
	_, err = f.svc.UseReferral(ctx, aliceID, page.Code)
	wantErr(t, err, "referral_self")
	_, err = f.svc.UseReferral(ctx, uuid.New(), "NOPE123")
	wantErr(t, err, "referral_not_found")
	old, oldID := newCustomer()
	f.orderTo(t, old, "1 Elgin Road", nil)
	_, err = f.svc.UseReferral(ctx, oldID, page.Code)
	wantErr(t, err, "referral_not_new")

	// A friend joins (typed in lower case with a space); pressing twice is fine.
	bob, bobID := newCustomer()
	for range 2 {
		got, err := f.svc.UseReferral(ctx, bobID, " "+page.Code[:3]+" "+page.Code[3:])
		if err != nil || got.Claim == nil || got.Claim.Status != "waiting" || got.CanUseCode {
			t.Fatalf("join: %+v %v", got, err)
		}
	}
	oldPage, _ := f.svc.Referral(ctx, oldID)
	_, err = f.svc.UseReferral(ctx, bobID, oldPage.Code)
	wantErr(t, err, "referral_already")
	bobPage, _ := f.svc.Referral(ctx, bobID)
	_, err = f.svc.UseReferral(ctx, aliceID, bobPage.Code)
	wantErr(t, err, "referral_not_new")

	// Too small an order pays nobody; the next one pays both, once.
	f.orderTo(t, bob, "7 Lake Road", func(c *Cart) { c.Lines = []CartLine{{ItemID: f.kebab, Quantity: 1}} })
	if f.balance(t, bob) != 0 {
		t.Fatal("paid for a small order")
	}
	f.orderTo(t, bob, "7 Lake Road", nil)
	f.orderTo(t, bob, "7 Lake Road", nil)
	if b, a := f.balance(t, bob), f.balance(t, alice); b != 7500 || a != 5000 {
		t.Fatalf("bob %d alice %d", b, a)
	}

	// Past the monthly limit the friend still gets theirs.
	cara, caraID := newCustomer()
	if _, err := f.svc.UseReferral(ctx, caraID, page.Code); err != nil {
		t.Fatal(err)
	}
	f.orderTo(t, cara, "9 Ballygunge Place", nil)
	if c, a := f.balance(t, cara), f.balance(t, alice); c != 7500 || a != 5000 {
		t.Fatalf("cara %d alice %d", c, a)
	}

	// The same door as the referrer, written differently, is refused; staff can allow it.
	rules.MonthlyLimit = 5
	if _, err := f.svc.SetReferralRules(ctx, rules, uuid.New()); err != nil {
		t.Fatal(err)
	}
	dev, devID := newCustomer()
	if _, err := f.svc.UseReferral(ctx, devID, page.Code); err != nil {
		t.Fatal(err)
	}
	f.orderTo(t, dev, "18, park street  flat-3b", nil)
	if f.balance(t, dev) != 0 {
		t.Fatal("paid for the same door")
	}
	rep, err := f.svc.ReferralReport(ctx, httpx.Page{Limit: 10})
	if err != nil || rep.Last.Joined != 3 || rep.Last.Rewarded != 2 || rep.Last.ReferrerPaise != 5000 || len(rep.Refused) != 1 || rep.Refused[0].OrderCode == "" {
		t.Fatalf("report %+v %v", rep, err)
	}
	if err := f.svc.AllowReferral(ctx, rep.Refused[0].ID, uuid.New()); err != nil {
		t.Fatal(err)
	}
	wantErr(t, f.svc.AllowReferral(ctx, rep.Refused[0].ID, uuid.New()), "not_refused")
	if d, a := f.balance(t, dev), f.balance(t, alice); d != 7500 || a != 10000 {
		t.Fatalf("dev %d alice %d", d, a)
	}
	if page, _ = f.svc.Referral(ctx, aliceID); page.EarnedPaise != 10000 || page.ThisMonth != 2 || len(page.Friends) != 3 {
		t.Fatalf("alice's page %+v", page)
	}

	// Late orders don't count, and a pick-up order never does.
	eve, eveID := newCustomer()
	if _, err := f.svc.UseReferral(ctx, eveID, page.Code); err != nil {
		t.Fatal(err)
	}
	f.topUp(t, eveID, 200000)
	f.cat.pc.Restaurant.OffersPickup = true
	cart := f.cart()
	cart.Fulfilment, cart.TipPaise = Pickup, 0
	pickup, err := f.svc.Place(ctx, eveID, PlaceRequest{Cart: cart, PaymentMethod: "wallet", IdempotencyKey: uuid.NewString()})
	if err != nil {
		t.Fatal(err)
	}
	before := f.balance(t, eve)
	f.deliver(t, pickup.ID)
	if _, err := f.svc.pool.Exec(ctx, `UPDATE orders.referrals SET expires_at = now() WHERE friend_id = $1`, eveID); err != nil {
		t.Fatal(err)
	}
	f.orderTo(t, eve, "3 Hazra Road", nil)
	if f.balance(t, eve) != before {
		t.Fatal("paid a pick-up or late order")
	}
	if got, _ := f.svc.Referral(ctx, eveID); got.Claim.Status != "expired" {
		t.Fatalf("eve %+v", got.Claim)
	}
	if _, err := f.svc.MyData(ctx, aliceID); err != nil {
		t.Fatal(err)
	}
}
