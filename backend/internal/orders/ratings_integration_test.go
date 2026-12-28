package orders

import (
	"context"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"

	"github.com/kaushik199501/food-delivery-app/backend/internal/platform/auth"
)

func outboxCount(t *testing.T, f *fixture, ctx context.Context, topic string) int {
	t.Helper()
	var n int
	if err := f.svc.pool.QueryRow(ctx, `SELECT count(*) FROM orders.outbox WHERE topic = $1`, topic).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

func TestRatingsAndTips(t *testing.T) {
	f := setup(t)
	ctx := context.Background()
	if _, err := f.svc.pool.Exec(ctx, `DELETE FROM orders.settings WHERE key = 'ratings'`); err != nil {
		t.Fatal(err)
	}
	cid, _ := f.customer.UserID()
	admin := claims("admin", auth.Role{Name: auth.RoleAdmin})
	adminID, _ := admin.UserID()

	// Not yet delivered: nothing to rate.
	open, err := f.svc.Place(ctx, cid, PlaceRequest{Cart: f.cart(), PaymentMethod: "cod", IdempotencyKey: uuid.NewString()})
	if err != nil {
		t.Fatal(err)
	}
	_, err = f.svc.Rate(ctx, cid, open.ID, RatingInput{FoodStars: 5})
	wantErr(t, err, "not_delivered")

	o := f.delivered(t, ctx)
	st, err := f.svc.RatingFor(ctx, cid, o.ID)
	if err != nil || !st.CanRate || !st.CanTip || !st.HasRider || st.Rating != nil || st.CheckoutTipPaise != 2000 {
		t.Fatalf("state: %+v %v", st, err)
	}
	five, four := 5, 4
	_, err = f.svc.Rate(ctx, cid, o.ID, RatingInput{FoodStars: 6})
	wantErr(t, err, "invalid_request")
	_, err = f.svc.Rate(ctx, cid, o.ID, RatingInput{FoodStars: 4, FoodTags: []string{"crunchy"}})
	wantErr(t, err, "invalid_request")
	r, err := f.svc.Rate(ctx, cid, o.ID, RatingInput{FoodStars: 4, DeliveryStars: &five, FoodTags: []string{"tasty", "tasty", "hot"},
		DeliveryTags: []string{"polite"}, Review: "  Lovely biryani, kebab a little dry.  "})
	if err != nil || r.ReviewStatus != "published" || len(r.FoodTags) != 2 || r.Review != "Lovely biryani, kebab a little dry." || *r.DeliveryStars != 5 {
		t.Fatalf("rated: %+v %v", r, err)
	}
	// Changed within the window: still one rating.
	if r, err = f.svc.Rate(ctx, cid, o.ID, RatingInput{FoodStars: 5, DeliveryStars: &five, Review: "Lovely biryani!"}); err != nil || r.FoodStars != 5 {
		t.Fatalf("changed: %+v %v", r, err)
	}
	if n := outboxCount(t, f, ctx, TopicRated); n != 2 {
		t.Fatalf("rated events %d", n)
	}

	// A second order with a phone number in the review waits for a moderator.
	o2 := f.delivered(t, ctx)
	r2, err := f.svc.Rate(ctx, cid, o2.ID, RatingInput{FoodStars: 2, DeliveryStars: &four, Review: "Cold. Call me on 9830012345"})
	if err != nil || r2.ReviewStatus != "pending" {
		t.Fatalf("flagged: %+v %v", r2, err)
	}
	pub, err := f.svc.PublicReviews(ctx, f.restaurant, 10, 0)
	if err != nil || pub.Summary.RatingCount != 2 || pub.Summary.Rating != 3.5 || pub.Summary.Stars[4] != 1 || pub.Summary.Stars[1] != 1 || len(pub.Reviews) != 1 {
		t.Fatalf("public: %+v %v", pub, err)
	}
	queue, _ := f.svc.AdminReviews(ctx, "pending", 10, 0)
	if len(queue) != 1 || queue[0].FlagReason != "has a phone number" || queue[0].CustomerID == nil {
		t.Fatalf("queue: %+v", queue)
	}
	if _, err := f.svc.Moderate(ctx, adminID, o2.ID, false); err != nil {
		t.Fatal(err)
	}
	// Same text again stays hidden; the restaurant sees the stars without the text.
	if r2, _ = f.svc.Rate(ctx, cid, o2.ID, RatingInput{FoodStars: 2, DeliveryStars: &four, Review: "Cold. Call me on 9830012345"}); r2.ReviewStatus != "hidden" {
		t.Fatalf("re-sent hidden review: %+v", r2)
	}
	mine, err := f.svc.RestaurantRatings(ctx, f.owner, f.restaurant, 10, 0)
	if err != nil || len(mine.Ratings) != 2 || mine.Ratings[0].Review != "" || mine.Ratings[0].DeliveryStars != nil {
		t.Fatalf("restaurant view: %+v %v", mine, err)
	}
	if _, err := f.svc.RestaurantRatings(ctx, f.owner, uuid.New(), 10, 0); err == nil {
		t.Fatal("another restaurant's ratings")
	}

	// The restaurant answers in public; contact details are refused.
	_, err = f.svc.Reply(ctx, f.owner, o.ID, "Thanks! Call 9830012345 for catering")
	wantErr(t, err, "reply_flagged")
	if v, err := f.svc.Reply(ctx, f.owner, o.ID, "Thank you, see you again!"); err != nil || v.Reply == "" {
		t.Fatalf("reply: %+v %v", v, err)
	}
	if pub, _ = f.svc.PublicReviews(ctx, f.restaurant, 10, 0); pub.Reviews[0].Reply == "" {
		t.Fatal("reply not public")
	}

	// The rider's own rating.
	rr, err := f.svc.RiderRatingFor(ctx, f.riderID)
	if err != nil || rr.RatingCount != 2 || rr.Rating != 4.5 {
		t.Fatalf("rider rating: %+v %v", rr, err)
	}

	// ---- Tips after delivery ----
	_, err = f.svc.AddTip(ctx, cid, o.ID, TipInput{AmountPaise: 3000, Method: "wallet"})
	wantErr(t, err, "wallet_low")
	if _, err := f.svc.pool.Exec(ctx, `INSERT INTO payments.wallets (customer_id, balance_paise) VALUES ($1, 10000)
		ON CONFLICT (customer_id) DO UPDATE SET balance_paise = 10000`, cid); err != nil {
		t.Fatal(err)
	}
	_, err = f.svc.AddTip(ctx, cid, o.ID, TipInput{AmountPaise: 60000, Method: "wallet"})
	wantErr(t, err, "invalid_request")
	tip, err := f.svc.AddTip(ctx, cid, o.ID, TipInput{AmountPaise: 3000, Method: "wallet"})
	if err != nil || tip.Tip.Status != "paid" || tip.CheckoutURL != "" {
		t.Fatalf("wallet tip: %+v %v", tip, err)
	}
	_, err = f.svc.AddTip(ctx, cid, o.ID, TipInput{AmountPaise: 2000, Method: "wallet"})
	wantErr(t, err, "already_tipped")
	if w, _ := f.pay.Wallet(ctx, cid, 0); w.BalancePaise != 7000 {
		t.Fatalf("wallet after tip %d", w.BalancePaise)
	}

	// Online: pending until the gateway confirms; the order's own payment record is untouched.
	tip2, err := f.svc.AddTip(ctx, cid, o2.ID, TipInput{AmountPaise: 5000, Method: "online"})
	if err != nil || tip2.Tip.Status != "pending" || tip2.CheckoutURL == "" {
		t.Fatalf("online tip: %+v %v", tip2, err)
	}
	r3 := chi.NewRouter()
	f.sim.Routes(r3)
	req := httptest.NewRequest("POST", tip2.CheckoutURL, strings.NewReader("method=upi&outcome=pay"))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	r3.ServeHTTP(httptest.NewRecorder(), req)
	st2, err := f.svc.TipCheck(ctx, cid, o2.ID)
	if err != nil || st2.Tip == nil || st2.Tip.Status != "paid" || st2.CanTip {
		t.Fatalf("after paying the tip: %+v %v", st2, err)
	}
	if n := outboxCount(t, f, ctx, TopicTip); n != 2 {
		t.Fatalf("tip events %d", n)
	}
	if rr, _ = f.svc.RiderRatingFor(ctx, f.riderID); rr.TipsPaise30d != 8000 || rr.TipsCount30d != 2 {
		t.Fatalf("rider tips: %+v", rr)
	}

	// Too late to rate or tip.
	o3 := f.delivered(t, ctx)
	if _, err := f.svc.pool.Exec(ctx, `UPDATE orders.orders SET delivered_at = now() - interval '8 days' WHERE id = $1`, o3.ID); err != nil {
		t.Fatal(err)
	}
	_, err = f.svc.Rate(ctx, cid, o3.ID, RatingInput{FoodStars: 3})
	wantErr(t, err, "too_late")
	_, err = f.svc.AddTip(ctx, cid, o3.ID, TipInput{AmountPaise: 2000, Method: "wallet"})
	wantErr(t, err, "too_late")
}
