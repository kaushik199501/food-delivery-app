package orders

import (
	"context"
	"strings"
	"sync"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/kaushik199501/food-delivery-app/backend/internal/platform/httpx"
)

func (f *fixture) gift(t *testing.T, buyer uuid.UUID, paise int64) *GiftCard {
	t.Helper()
	ctx := context.Background()
	b, err := f.svc.BuyGiftCard(ctx, buyer, GiftRequest{AmountPaise: paise, ToName: "Mitali", FromName: "Rahul", Message: "Shubho janmodin!",
		IdempotencyKey: uuid.NewString(), ReturnURL: "fdcustomer://gift-cards"})
	if err != nil || b.CheckoutURL == "" || b.Card.Code != "" {
		t.Fatalf("buy: %+v %v", b, err)
	}
	f.payAt(t, b.CheckoutURL)
	c, err := f.svc.CheckGiftCard(ctx, buyer, b.Card.ID)
	if err != nil || c.Status != "active" || len(c.Code) != 16 || !strings.HasSuffix(c.URL, "/gift#"+c.Code) || c.RefundUntil == nil {
		t.Fatalf("paid: %+v %v", c, err)
	}
	return c
}

func TestGiftCard(t *testing.T) {
	f := setup(t)
	f.svc.SetGiftSecret("test")
	ctx := context.Background()
	if _, err := f.svc.pool.Exec(ctx, `TRUNCATE orders.gift_cards`); err != nil {
		t.Fatal(err)
	}
	_, buyer := newCustomer()
	_, friendID := newCustomer()

	req := GiftRequest{AmountPaise: 5000, IdempotencyKey: uuid.NewString()}
	_, err := f.svc.BuyGiftCard(ctx, buyer, req)
	wantErr(t, err, "invalid_request")

	// Not paid yet: the code doesn't work, and a retry is the same card.
	req = GiftRequest{AmountPaise: 50000, IdempotencyKey: uuid.NewString(), ReturnURL: "fdcustomer://gift-cards"}
	one, err := f.svc.BuyGiftCard(ctx, buyer, req)
	if err != nil {
		t.Fatal(err)
	}
	two, err := f.svc.BuyGiftCard(ctx, buyer, req)
	if err != nil || two.Card.ID != one.Card.ID {
		t.Fatalf("retry: %+v %v", two, err)
	}
	_, err = f.svc.RedeemGift(ctx, friendID, f.svc.giftCode(one.Card.ID))
	wantErr(t, err, "gift_not_found")

	card := f.gift(t, buyer, 50000)
	_, err = f.svc.CheckGiftCard(ctx, friendID, card.ID)
	wantErr(t, err, "gift_not_found")
	look, err := f.svc.LookAtGift(ctx, strings.ToLower(card.Code[:4]+" "+card.Code[4:8]+"-"+card.Code[8:]))
	if err != nil || look.AmountPaise != 50000 || look.FromName != "Rahul" || look.Status != "active" {
		t.Fatalf("look %+v %v", look, err)
	}

	// Two people race for one card: one wallet gets it.
	_, otherID := newCustomer()
	var wg sync.WaitGroup
	won := make(chan uuid.UUID, 2)
	for _, id := range []uuid.UUID{friendID, otherID} {
		wg.Go(func() {
			if _, err := f.svc.RedeemGift(ctx, id, card.Code); err == nil {
				won <- id
			}
		})
	}
	wg.Wait()
	close(won)
	if len(won) != 1 {
		t.Fatalf("%d people redeemed one card", len(won))
	}
	winner := <-won
	if r, err := f.svc.RedeemGift(ctx, winner, card.Code); err != nil || r.BalancePaise != 50000 {
		t.Fatalf("again: %+v %v", r, err)
	}
	_, err = f.svc.CancelGiftCard(ctx, buyer, card.ID)
	wantErr(t, err, "gift_used")

	// Taking an unused card back sends the money to where it came from.
	back := f.gift(t, buyer, 20000)
	for range 2 {
		if c, err := f.svc.CancelGiftCard(ctx, buyer, back.ID); err != nil || c.Status != "cancelled" || c.Code != "" {
			t.Fatalf("cancel: %+v %v", c, err)
		}
	}
	_, err = f.svc.RedeemGift(ctx, friendID, back.Code)
	wantErr(t, err, "gift_cancelled")
	var refunds int
	if err := f.svc.pool.QueryRow(ctx, `SELECT count(*) FROM payments.refunds WHERE order_id = $1 AND destination = 'source'`, back.ID).Scan(&refunds); err != nil || refunds != 1 {
		t.Fatalf("refunds %d %v", refunds, err)
	}

	// After a week no refund; a month before the end a reminder; then it expires.
	late := f.gift(t, buyer, 30000)
	move := func(sql string) {
		t.Helper()
		if _, err := f.svc.pool.Exec(ctx, `UPDATE orders.gift_cards SET `+sql+` WHERE id = $1`, late.ID); err != nil {
			t.Fatal(err)
		}
		if err := f.svc.TidyGiftCards(ctx); err != nil {
			t.Fatal(err)
		}
	}
	move(`paid_at = now() - interval '340 days', expires_at = now() + interval '25 days'`)
	_, err = f.svc.CancelGiftCard(ctx, buyer, late.ID)
	wantErr(t, err, "gift_not_refundable")
	move(`expires_at = now()`)
	_, err = f.svc.RedeemGift(ctx, friendID, late.Code)
	wantErr(t, err, "gift_expired")
	var events string
	if err := f.svc.pool.QueryRow(ctx, `SELECT string_agg(payload->>'event', ' ' ORDER BY id) FROM orders.outbox WHERE key = $1`, late.ID.String()).Scan(&events); err != nil || events != "paid ending expired" {
		t.Fatalf("events %q %v", events, err)
	}

	// The daily limit.
	f.gift(t, buyer, giftMaxPaise)
	_, err = f.svc.BuyGiftCard(ctx, buyer, GiftRequest{AmountPaise: giftMaxPaise, IdempotencyKey: uuid.NewString()})
	wantErr(t, err, "gift_limit")

	cards, err := f.svc.GiftCards(ctx, buyer)
	if err != nil || len(cards) != 4 {
		t.Fatalf("list %d %v", len(cards), err)
	}
	a, err := f.svc.AdminGiftCards(ctx, "", httpx.Page{Limit: 2})
	if err != nil || a.UnusedCards != 1 || a.UnusedPaise != giftMaxPaise || len(a.Cards) != 2 || !a.HasMore {
		t.Fatalf("admin %+v %v", a, err)
	}

	// A deleted buyer's words go; the card they sent stays good.
	if err := pgx.BeginFunc(ctx, f.svc.pool, func(tx pgx.Tx) error { return f.svc.Erase(ctx, tx, buyer) }); err != nil {
		t.Fatal(err)
	}
	if look, err := f.svc.LookAtGift(ctx, cards[0].Code); err != nil || look.FromName != "" || look.Status != "active" {
		t.Fatalf("after erasing: %+v %v", look, err)
	}
}

func TestGiftCode(t *testing.T) {
	s := &Service{giftSecret: []byte("k")}
	id := uuid.New()
	a := s.giftCode(id)
	if a != s.giftCode(id) || len(a) != 16 || a == s.giftCode(uuid.New()) || strings.Trim(a, codeAlphabet) != "" {
		t.Fatalf("code %q", a)
	}
}
