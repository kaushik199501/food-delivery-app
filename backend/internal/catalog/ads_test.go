package catalog

import (
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/kaushik199501/food-delivery-app/backend/internal/catalog/catalogdb"
)

func TestAuction(t *testing.T) {
	bid := func(paise int64, q float64) adBid {
		return adBid{ad: catalogdb.LiveAdsRow{ID: uuid.New(), BidPaise: paise}, quality: q}
	}
	// A better-liked place wins with a lower bid and pays less than it offered.
	a, b, c := bid(1000, 0.9), bid(900, 1.1), bid(300, 1)
	got := auction([]adBid{a, b, c}, 2, 200)
	if len(got) != 2 || got[0].ad.ID != b.ad.ID || got[1].ad.ID != a.ad.ID {
		t.Fatalf("order: %+v", got)
	}
	if got[0].price != 820 { // 1000 × 0.9 / 1.1 = 818.2, up to 10 paise
		t.Errorf("first pays %d, want 820", got[0].price)
	}
	if got[1].price != 340 { // 300 / 0.9 = 333.3
		t.Errorf("second pays %d, want 340", got[1].price)
	}
	if one := auction([]adBid{bid(5000, 1)}, 2, 200); one[0].price != 200 {
		t.Errorf("alone pays %d, want the lowest price", one[0].price)
	}
	x, y := bid(505, 1), bid(505, 1)
	if tie := auction([]adBid{x, y}, 1, 200); len(tie) != 1 || tie[0].price != 505 {
		t.Errorf("never above its own bid: %+v", tie)
	}
}

func TestAdToken(t *testing.T) {
	now := time.Date(2027, 1, 5, 12, 0, 0, 0, time.UTC)
	a := &Ads{key: []byte("k"), now: func() time.Time { return now }}
	id := uuid.New()
	tok := a.token(id, AdSearch, 340)
	if c, p, price, ok := a.readToken(tok); !ok || c != id || p != AdSearch || price != 340 {
		t.Fatalf("read back %v %s %d %v", c, p, price, ok)
	}
	for _, bad := range []string{"", "x", tok[:len(tok)-2] + "AA", "AAAA" + tok[4:]} {
		if _, _, _, ok := a.readToken(bad); ok {
			t.Errorf("accepted %q", bad)
		}
	}
	now = now.Add(adTokenTTL + time.Second)
	if _, _, _, ok := a.readToken(tok); ok {
		t.Error("accepted an old token")
	}
}

func TestAdRules(t *testing.T) {
	if err := DefaultAdRules().Validate(); err != nil {
		t.Fatal(err)
	}
	for _, change := range []func(*AdRules){
		func(r *AdRules) { r.MinBidPaise = 10 },
		func(r *AdRules) { r.MaxBidPaise = 100 },
		func(r *AdRules) { r.MinBudgetPaise = 900 },
		func(r *AdRules) { r.HomeSlots = 9 },
	} {
		r := DefaultAdRules()
		change(&r)
		if r.Validate() == nil {
			t.Errorf("accepted %+v", r)
		}
	}
}
