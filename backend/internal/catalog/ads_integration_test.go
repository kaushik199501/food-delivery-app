package catalog

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"os"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/kaushik199501/food-delivery-app/backend/internal/catalog/catalogdb"
	"github.com/kaushik199501/food-delivery-app/backend/internal/platform/cache"
	"github.com/kaushik199501/food-delivery-app/backend/internal/platform/db"
)

// Sponsored listings (#46) against real Postgres, rolled back: review, the
// places they win, what a click costs, budgets, results and billing.
func TestAds(t *testing.T) {
	url := os.Getenv("DATABASE_URL")
	if url == "" {
		t.Skip("DATABASE_URL not set")
	}
	ctx := context.Background()
	pool, err := db.Open(ctx, url)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	tx, err := pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	_, err = tx.Exec(ctx, `DELETE FROM catalog.zones`)
	must(err)
	const lat, lng = 23.40, 87.40
	add := func(name, cuisine string, dLat float64) (id uuid.UUID) {
		must(tx.QueryRow(ctx, `INSERT INTO catalog.restaurants (slug, name, address, area, location, avg_cost_for_two_paise, cuisines)
			VALUES ('ad-'||gen_random_uuid(), $1, 'x', 'Test Area', ST_SetSRID(ST_MakePoint($2, $3), 4326)::geography, 40000, ARRAY[$4::text]) RETURNING id`,
			name, lng, lat+dLat, cuisine).Scan(&id))
		return id
	}
	add("Nearest", "thai", 0) // first in the list anyway
	one, two, three := add("Kosha One", "bengali", 0.001), add("Kosha Two", "bengali", 0.002), add("Wok Three", "chinese", 0.003)
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	svc := NewService(catalogdb.New(tx), cache.NewMemory(), time.Minute, log)
	a := NewAds(tx, svc, "secret", log)
	now := time.Date(2027, 1, 5, 12, 0, 0, 0, Kolkata)
	a.now = func() time.Time { return now }
	must(a.rules.Put(ctx, DefaultAdRules(), uuid.New()))
	boss := uuid.New()

	in := AdInput{BidPaise: 1000, DailyBudgetPaise: 10000, InHome: true, InSearch: true}
	for _, bad := range []func(*AdInput){
		func(x *AdInput) { x.BidPaise = 100 },
		func(x *AdInput) { x.DailyBudgetPaise = 500 },
		func(x *AdInput) { x.BidPaise, x.DailyBudgetPaise = 5000, 20000 }, // four clicks a day
		func(x *AdInput) { x.InHome, x.InSearch = false, false },
		func(x *AdInput) { x.StartsOn = "2027-01-04" },
		func(x *AdInput) { x.EndsOn = "2027-01-04" },
	} {
		x := in
		bad(&x)
		if _, err := a.Create(ctx, one, boss, x); !errors.Is(err, ErrInvalid) {
			t.Errorf("%+v: %v", x, err)
		}
	}
	ad1, err := a.Create(ctx, one, boss, in)
	must(err)
	// Nothing shows before our team said yes, and the owner can't skip that.
	c, err := a.Change(ctx, one, ad1.ID, AdChange{AdInput: in, Status: "running"})
	must(err)
	if c.Status != "review" {
		t.Fatalf("owner started an ad in review: %s", c.Status)
	}
	home := func() []Ad {
		t.Helper()
		feed, err := svc.Home(ctx, lat, lng)
		must(err)
		return feed.Ads
	}
	if got := home(); len(got) != 0 {
		t.Fatalf("unapproved ad shown: %+v", got)
	}
	if _, err := a.Decide(ctx, ad1.ID, boss, "reject", ""); !errors.Is(err, ErrInvalid) {
		t.Errorf("rejected without a reason: %v", err)
	}
	if _, err := a.Decide(ctx, ad1.ID, boss, "stop", "why not"); !errors.Is(err, ErrConflict) {
		t.Errorf("stopped an ad in review: %v", err)
	}
	_, err = a.Decide(ctx, ad1.ID, boss, "approve", "")
	must(err)

	in2 := in
	in2.BidPaise = 600
	for _, r := range []uuid.UUID{two, three} {
		ad, err := a.Create(ctx, r, boss, in2)
		must(err)
		_, err = a.Decide(ctx, ad.ID, boss, "approve", "")
		must(err)
	}
	got := home()
	if len(got) != 2 || got[0].Restaurant.ID != one {
		t.Fatalf("home ads: %+v", got)
	}
	_, _, price, ok := a.readToken(got[0].Token)
	if !ok || price != 600 {
		t.Fatalf("first place costs %d, want just enough to beat 600", price)
	}
	tok := got[0].Token

	// Search shows only what matches, and not what is already first.
	sr, err := svc.Search(ctx, lat, lng, "bengali", DietFilter{})
	must(err)
	if len(sr.Restaurants) != 2 || len(sr.Ads) != 1 || sr.Ads[0].Restaurant.ID != sr.Restaurants[1].ID {
		t.Fatalf("search ads: %+v", sr.Ads)
	}
	if sr, err = svc.Search(ctx, lat, lng, "chinese", DietFilter{}); err != nil || len(sr.Ads) != 0 {
		t.Fatalf("an ad for the only result: %+v %v", sr.Ads, err)
	}

	// Clicks: one a day per visitor, never past the budget, never for made-up links.
	customer := uuid.New()
	click := func(tok string, v Visitor) {
		t.Helper()
		must(a.Click(ctx, tok, v))
	}
	click(tok, Visitor{UserID: customer, Address: "1.1.1.1", Agent: "app"})
	click(tok, Visitor{UserID: customer, Address: "2.2.2.2", Agent: "web"})
	click("made-up", Visitor{Address: "3.3.3.3"})
	click(tok, Visitor{Address: "4.4.4.4", Agent: "x"})
	click(tok, Visitor{Address: "4.4.4.4", Agent: "x"})
	day := func() AdDayResults {
		t.Helper()
		p, err := a.ForRestaurant(ctx, one)
		must(err)
		if len(p.Days) != 1 || p.Current == nil {
			t.Fatalf("page: %+v", p)
		}
		return p.Days[0]
	}
	if d := day(); d.Clicks != 2 || d.SpendPaise != 1200 || d.Day != "2027-01-05" {
		t.Fatalf("after five taps: %+v", d)
	}
	for i := range 40 {
		click(tok, Visitor{Address: uuid.NewString(), Agent: string(rune('a' + i))})
	}
	if d := day(); d.Clicks != 16 || d.SpendPaise != 9600 {
		t.Fatalf("budget of ₹100 at ₹6 a click: %+v", d)
	}
	a.forget()
	for _, x := range home() {
		if x.Restaurant.ID == one {
			t.Fatal("still shown with the budget used up")
		}
	}
	// One address can't run up a rival's bill.
	_, _, p2, _ := a.readToken(got[1].Token)
	for i := range 40 {
		click(got[1].Token, Visitor{Address: "9.9.9.9", Agent: string(rune('a' + i))})
	}
	var paid int
	must(tx.QueryRow(ctx, `SELECT count(*) FROM catalog.ad_clicks WHERE address = $1 AND price_paise > 0`, a.sign([]byte("address 9.9.9.9"))).Scan(&paid))
	if paid > maxAddressPaid || int64(paid)*p2 > 10000 || paid == 0 {
		t.Fatalf("one address paid for %d clicks at %d", paid, p2)
	}

	// An order within a day counts once, however often the event comes.
	e := orderEvent{OrderID: uuid.New(), Status: "delivered", CustomerID: customer, RestaurantID: one, ItemsTotalPaise: 50000, RestaurantDiscountPaise: 5000, At: now.Add(time.Hour)}
	raw, _ := json.Marshal(e)
	must(svc.HandleEvent(ctx, TopicOrder, raw))
	must(svc.HandleEvent(ctx, TopicOrder, raw))
	stranger := e
	stranger.OrderID, stranger.CustomerID = uuid.New(), uuid.New()
	must(a.Delivered(ctx, stranger))
	must(a.flushShown(ctx))
	if d := day(); d.Orders != 1 || d.SalesPaise != 45000 || d.Shown == 0 {
		t.Fatalf("results: %+v", d)
	}

	// Billing waits for the day to end, then happens once.
	if days, err := a.Unbilled(ctx); err != nil || len(days) != 0 {
		t.Fatalf("billed a day still running: %+v %v", days, err)
	}
	now = time.Date(2027, 1, 6, 0, 5, 0, 0, Kolkata)
	if days, _ := a.Unbilled(ctx); len(days) != 0 {
		t.Fatalf("no grace after midnight: %+v", days)
	}
	now = now.Add(10 * time.Minute)
	days, err := a.Unbilled(ctx)
	must(err)
	if len(days) != 2 {
		t.Fatalf("to bill: %+v", days)
	}
	must(a.Billed(ctx, days))
	if days, _ = a.Unbilled(ctx); len(days) != 0 {
		t.Fatalf("billed twice: %+v", days)
	}

	// Pause, end, and only then a new one.
	c, err = a.Change(ctx, one, ad1.ID, AdChange{Status: "paused"})
	must(err)
	if c.Status != "paused" || c.BidPaise != 1000 {
		t.Fatalf("paused: %+v", c)
	}
	if _, err := a.Change(ctx, two, ad1.ID, AdChange{Status: "ended"}); !errors.Is(err, ErrNotFound) {
		t.Fatalf("changed someone else's ad: %v", err)
	}
	_, err = a.Change(ctx, one, ad1.ID, AdChange{Status: "ended"})
	must(err)
	if _, err := a.Change(ctx, one, ad1.ID, AdChange{AdInput: in, Status: "running"}); !errors.Is(err, ErrConflict) {
		t.Fatalf("restarted an ended ad: %v", err)
	}
	_, err = a.Create(ctx, one, boss, in)
	must(err)

	list, err := a.AdminList(ctx, "review", 10, 0)
	must(err)
	if len(list.Ads) != 1 || list.Waiting != 1 || list.Totals.Clicks < 17 || list.Ads[0].RestaurantName != "Kosha One" {
		t.Fatalf("admin: %+v", list)
	}
	must(EraseCustomer(ctx, tx, customer))
	var left int
	must(tx.QueryRow(ctx, `SELECT count(*) FROM catalog.ad_clicks WHERE user_id = $1`, customer).Scan(&left))
	if left != 0 {
		t.Fatal("a deleted account is still tied to its taps")
	}
}
