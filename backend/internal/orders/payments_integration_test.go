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

// checkout opens a payment for the order and goes through the test gateway's
// page as a customer would; outcome is "pay" or "fail". It returns where the
// page sent the customer back to.
func (f *fixture) checkout(t *testing.T, orderID uuid.UUID, method, outcome string) *url.URL {
	t.Helper()
	cid, _ := f.customer.UserID()
	link, err := f.svc.Pay(context.Background(), cid, orderID, "fdcustomer://payment-done?order="+orderID.String())
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(link.CheckoutURL, "/v1/payments/sim/") || link.ExpiresAt.IsZero() {
		t.Fatalf("link: %+v", link)
	}
	r := chi.NewRouter()
	f.sim.Routes(r)
	page := httptest.NewRecorder()
	r.ServeHTTP(page, httptest.NewRequest("GET", link.CheckoutURL, nil))
	if page.Code != 200 || !strings.Contains(page.Body.String(), "Pay ₹") || !strings.Contains(page.Body.String(), "No real money") {
		t.Fatalf("checkout page %d: %s", page.Code, page.Body.String())
	}
	form := url.Values{"method": {method}, "outcome": {outcome}}
	req := httptest.NewRequest("POST", link.CheckoutURL, strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	res := httptest.NewRecorder()
	r.ServeHTTP(res, req)
	if res.Code != http.StatusSeeOther {
		t.Fatalf("pay: %d %s", res.Code, res.Body.String())
	}
	to, _ := url.Parse(res.Header().Get("Location"))
	return to
}

func (f *fixture) outboxTopics(t *testing.T, orderID uuid.UUID) []string {
	t.Helper()
	rows, err := f.svc.pool.Query(context.Background(), `SELECT topic FROM orders.outbox WHERE key = $1 ORDER BY id`, orderID.String())
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var s string
		_ = rows.Scan(&s)
		out = append(out, s)
	}
	return out
}

func TestOnlinePayment(t *testing.T) {
	f := setup(t)
	ctx := context.Background()
	cid, _ := f.customer.UserID()

	o, err := f.svc.Place(ctx, cid, PlaceRequest{Cart: f.cart(), PaymentMethod: "online", IdempotencyKey: uuid.NewString()})
	if err != nil {
		t.Fatal(err)
	}
	if o.Status != StatusAwaitingPayment || o.PaymentStatus != "pending" || o.PaymentExpiresAt == nil {
		t.Fatalf("placed online: %+v", o)
	}
	// The restaurant doesn't see an unpaid order, and nothing is announced.
	if _, err := f.svc.Get(ctx, f.owner, o.ID); err == nil {
		t.Fatal("restaurant can see an unpaid order")
	}
	if b, _ := f.svc.RestaurantBoard(ctx, f.owner, f.restaurant); len(b) != 0 {
		t.Fatalf("board shows unpaid order: %d", len(b))
	}
	if got := f.outboxTopics(t, o.ID); len(got) != 0 {
		t.Fatalf("announced before payment: %v", got)
	}

	// Only app links are allowed as the way back.
	if _, err := f.svc.Pay(ctx, cid, o.ID, "https://evil.example/steal"); err == nil {
		t.Fatal("web return address accepted")
	}

	// A failed payment leaves the order waiting; trying again works.
	back := f.checkout(t, o.ID, payments.MethodCard, "fail")
	if back.Scheme != "fdcustomer" || back.Query().Get("status") != "failed" || back.Query().Get("order") != o.ID.String() {
		t.Fatalf("return after failure: %s", back)
	}
	if v, _ := f.svc.CheckPayment(ctx, cid, o.ID); v.Status != StatusAwaitingPayment {
		t.Fatalf("after a failed payment: %s", v.Status)
	}
	back = f.checkout(t, o.ID, payments.MethodUPI, "pay")
	if back.Query().Get("status") != "captured" {
		t.Fatalf("return after paying: %s", back)
	}
	v, err := f.svc.CheckPayment(ctx, cid, o.ID)
	if err != nil {
		t.Fatal(err)
	}
	if v.Status != StatusPlaced || v.PaymentStatus != "paid" || v.PaymentExpiresAt != nil {
		t.Fatalf("after paying: %+v", v)
	}
	if got := f.outboxTopics(t, o.ID); len(got) != 1 || got[0] != TopicOrderPlaced {
		t.Fatalf("outbox after paying: %v", got)
	}
	if _, err := f.svc.Get(ctx, f.owner, o.ID); err != nil {
		t.Fatalf("restaurant can't see the paid order: %v", err)
	}
	// Paying again is refused.
	if _, err := f.svc.Pay(ctx, cid, o.ID, ""); err == nil {
		t.Fatal("second payment opened for a paid order")
	}

	// Cancel with the refund to the wallet: instant.
	c, err := f.svc.Transition(ctx, f.customer, o.ID, Change{To: StatusCancelled, Reason: "ordered by mistake", RefundTo: payments.ToWallet})
	if err != nil {
		t.Fatal(err)
	}
	if c.PaymentStatus != "refunded" || c.RefundTo != payments.ToWallet {
		t.Fatalf("cancel: %+v", c)
	}
	w, _ := f.pay.Wallet(ctx, cid, 0)
	if w.BalancePaise != o.Bill.TotalPaise || len(w.Txns) != 1 || w.Txns[0].Kind != "refund" {
		t.Fatalf("wallet after refund: %+v", w)
	}

	// The quote offers the wallet; paying from it takes the balance.
	q, _ := f.svc.Quote(ctx, cid, f.cart())
	if q.WalletBalancePaise != o.Bill.TotalPaise {
		t.Fatalf("quote wallet: %d", q.WalletBalancePaise)
	}
	wo, err := f.svc.Place(ctx, cid, PlaceRequest{Cart: f.cart(), PaymentMethod: "wallet", IdempotencyKey: uuid.NewString()})
	if err != nil {
		t.Fatal(err)
	}
	if wo.Status != StatusPlaced || wo.PaymentStatus != "paid" {
		t.Fatalf("wallet order: %+v", wo)
	}
	if bal, _ := f.pay.Balance(ctx, cid); bal != 0 {
		t.Fatalf("wallet after paying: %d", bal)
	}
	_, err = f.svc.Place(ctx, cid, PlaceRequest{Cart: f.cart(), PaymentMethod: "wallet", IdempotencyKey: uuid.NewString()})
	wantErr(t, err, "wallet_low")

	// The restaurant rejects the wallet order: the money goes back to the wallet.
	if _, err := f.svc.Transition(ctx, f.owner, wo.ID, Change{To: StatusRejected, Reason: "out of mutton"}); err != nil {
		t.Fatal(err)
	}
	if bal, _ := f.pay.Balance(ctx, cid); bal != wo.Bill.TotalPaise {
		t.Fatalf("wallet after reject: %d", bal)
	}

	// Refund to source: queued, then sent to the gateway.
	o2, _ := f.svc.Place(ctx, cid, PlaceRequest{Cart: f.cart(), PaymentMethod: "online", IdempotencyKey: uuid.NewString()})
	f.checkout(t, o2.ID, payments.MethodNetbanking, "pay")
	c2, err := f.svc.Transition(ctx, f.customer, o2.ID, Change{To: StatusCancelled, Reason: "late"})
	if err != nil {
		t.Fatal(err)
	}
	if c2.RefundTo != payments.ToSource {
		t.Fatalf("default refund: %s", c2.RefundTo)
	}
	if n, err := f.pay.SendRefunds(ctx); err != nil || n != 1 {
		t.Fatalf("send refunds: %d %v", n, err)
	}
	var refunded int64
	_ = f.svc.pool.QueryRow(ctx, `SELECT refunded_paise FROM payments.sim_gateway WHERE status = 'captured' AND method = 'netbanking'`).Scan(&refunded)
	if refunded != o2.Bill.TotalPaise {
		t.Fatalf("gateway refunded %d", refunded)
	}
	if n, _ := f.pay.SendRefunds(ctx); n != 0 {
		t.Fatal("refund sent twice")
	}
}

func TestPaymentExpiryAndLatePayments(t *testing.T) {
	f := setup(t)
	ctx := context.Background()
	cid, _ := f.customer.UserID()
	place := func() *OrderView {
		o, err := f.svc.Place(ctx, cid, PlaceRequest{Cart: f.cart(), PaymentMethod: "online", IdempotencyKey: uuid.NewString()})
		if err != nil {
			t.Fatal(err)
		}
		return o
	}
	expire := func(id uuid.UUID) {
		if _, err := f.svc.pool.Exec(ctx, `UPDATE orders.orders SET payment_expires_at = now() - interval '1 second' WHERE id = $1`, id); err != nil {
			t.Fatal(err)
		}
	}

	// Never paid: cancelled by the system.
	unpaid := place()
	expire(unpaid.ID)
	// Paid, but the webhook was lost: the expiry job asks the gateway and places it.
	lost := place()
	link, _ := f.svc.Pay(ctx, cid, lost.ID, "")
	poid := strings.TrimPrefix(link.CheckoutURL, "/v1/payments/sim/")
	if _, err := f.svc.pool.Exec(ctx, `UPDATE payments.sim_gateway SET status = 'captured', provider_payment_id = 'simpay_lost', method = 'upi', captured_at = now() WHERE provider_order_id = $1`, poid); err != nil {
		t.Fatal(err)
	}
	expire(lost.ID)
	n, err := f.svc.ExpireUnpaid(ctx)
	if err != nil || n != 1 {
		t.Fatalf("expired %d, %v", n, err)
	}
	if v, _ := f.svc.CheckPayment(ctx, cid, unpaid.ID); v.Status != StatusCancelled || v.CancelReason != "payment not completed in time" {
		t.Fatalf("unpaid: %+v", v)
	}
	if v, _ := f.svc.CheckPayment(ctx, cid, lost.ID); v.Status != StatusPlaced || v.PaymentStatus != "paid" {
		t.Fatalf("lost webhook: %+v", v)
	}

	// Cancelled while the customer was still on the payment page: the money goes straight back.
	late := place()
	link, _ = f.svc.Pay(ctx, cid, late.ID, "")
	if _, err := f.svc.Transition(ctx, f.customer, late.ID, Change{To: StatusCancelled, Reason: "changed my mind"}); err != nil {
		t.Fatal(err)
	}
	r := chi.NewRouter()
	f.sim.Routes(r)
	req := httptest.NewRequest("POST", link.CheckoutURL, strings.NewReader("method=upi&outcome=pay"))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	r.ServeHTTP(httptest.NewRecorder(), req)
	if n, _ := f.pay.SendRefunds(ctx); n != 1 {
		t.Fatalf("late payment not refunded: %d", n)
	}

	// Switching to cash.
	cash := place()
	v, err := f.svc.PayCash(ctx, cid, cash.ID)
	if err != nil || v.Status != StatusPlaced || v.PaymentMethod != "cod" {
		t.Fatalf("pay cash: %+v %v", v, err)
	}
	_, err = f.svc.PayCash(ctx, cid, cash.ID)
	wantErr(t, err, "not_awaiting_payment")

	// Reconciliation for today: everything we captured is at the gateway...
	today := time.Now()
	run, err := f.pay.Reconcile(ctx, today)
	if err != nil {
		t.Fatal(err)
	}
	if run.Mismatches != 0 || run.OursCount != 2 || run.Matched != 2 || run.OursPaise != run.TheirsPaise {
		t.Fatalf("clean run: %+v", run)
	}
	// ...until the books disagree.
	if _, err := f.svc.pool.Exec(ctx, `
		INSERT INTO payments.sim_gateway (provider_order_id, amount_paise, status, provider_payment_id, method, captured_at)
		VALUES ('simord_stray', 9900, 'captured', 'simpay_stray', 'upi', now());
		UPDATE payments.payments SET amount_paise = amount_paise + 100 WHERE provider_payment_id = 'simpay_lost';`); err != nil {
		t.Fatal(err)
	}
	run, err = f.pay.Reconcile(ctx, today)
	if err != nil {
		t.Fatal(err)
	}
	if run.Mismatches != 2 || run.Items[0].Kind != payments.AmountDiffers || run.Items[1].Kind != payments.MissingHere {
		t.Fatalf("mismatch run: %+v", run)
	}
	again, err := f.pay.ReconDay(ctx, today.In(payments.Kolkata))
	if err != nil || len(again.Items) != 2 {
		t.Fatalf("saved run: %+v %v", again, err)
	}
}

func TestWebhookSignature(t *testing.T) {
	f := setup(t)
	r := chi.NewRouter()
	payments.NewHandler(f.pay, nil, f.svc.log).Routes(r)
	body, sig := f.sim.Webhook(payments.GatewayPayment{ProviderOrderID: "x", Status: "captured"})
	req := httptest.NewRequest("POST", "/v1/payments/webhook/sim", strings.NewReader(string(body)))
	req.Header.Set(payments.SignatureHeader, sig+"0")
	res := httptest.NewRecorder()
	r.ServeHTTP(res, req)
	if res.Code != http.StatusUnauthorized {
		t.Fatalf("forged webhook: %d", res.Code)
	}
}
