package orders

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"errors"
	"net/http"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/kaushik199501/food-delivery-app/backend/internal/orders/ordersdb"
	"github.com/kaushik199501/food-delivery-app/backend/internal/payments"
	"github.com/kaushik199501/food-delivery-app/backend/internal/platform/auth"
	"github.com/kaushik199501/food-delivery-app/backend/internal/platform/httpx"
)

// Gift cards (#42). Bought online only, sent as a link or a code, and
// redeemed once, in full, into the wallet, where the money doesn't expire.
// An unused card lasts a year; the buyer can take it back in the first week.
// Until it is used the money is a liability in the ledger.
const (
	giftMinPaise   = 10000   // ₹100
	giftMaxPaise   = 1000000 // ₹10,000
	giftDailyPaise = 2000000 // ₹20,000 a customer may buy in 24 hours
	giftMonths     = 12
	giftRefundDays = 7
)

var (
	errGiftNotFound = newErr(http.StatusNotFound, "gift_not_found", "we don't know this gift card code; check each letter")
	errGiftUsed     = newErr(http.StatusConflict, "gift_used", "this gift card has already been added to a wallet")
	errGiftBack     = newErr(http.StatusConflict, "gift_cancelled", "the person who bought this gift card took it back")
	errGiftExpired  = newErr(http.StatusConflict, "gift_expired", "this gift card has expired")
	errGiftLimit    = newErr(http.StatusConflict, "gift_limit", "you can buy gift cards for up to ₹20,000 a day")
	errGiftNoRefund = newErr(http.StatusConflict, "gift_not_refundable", "this gift card can't be refunded any more")
)

// SetGiftSecret sets the key gift card codes are made from. Changing it later
// hides old codes from their buyers, but sent codes keep working.
func (s *Service) SetGiftSecret(secret string) { s.giftSecret = []byte(secret) }

// giftCode is a card's 16 characters, worked out from its id.
func (s *Service) giftCode(id uuid.UUID) string {
	m := hmac.New(sha256.New, s.giftSecret)
	m.Write([]byte("gift-card:"))
	m.Write(id[:])
	b := make([]byte, 0, 16)
	for _, x := range m.Sum(nil) {
		// Skip the values that would favour some letters.
		if n := byte(len(codeAlphabet)); x < 255/n*n && len(b) < 16 {
			b = append(b, codeAlphabet[x%n])
		}
	}
	for len(b) < 16 { // almost never: 32 bytes held too few usable values
		b = append(b, codeAlphabet[0])
	}
	return string(b)
}

func giftHash(code string) []byte {
	h := sha256.Sum256([]byte(code))
	return h[:]
}

// GiftCard is a card as its buyer sees it.
type GiftCard struct {
	ID          uuid.UUID `json:"id"`
	AmountPaise int64     `json:"amount_paise"`
	ToName      string    `json:"to_name"`
	FromName    string    `json:"from_name"`
	Message     string    `json:"message"`
	Status      string    `json:"status"` // pending, active, redeemed, cancelled, expired
	// Code and URL are set while the card can be used.
	Code        string     `json:"code,omitempty"`
	URL         string     `json:"url,omitempty"`
	BoughtAt    *time.Time `json:"bought_at,omitempty"`
	ExpiresAt   *time.Time `json:"expires_at,omitempty"`
	RefundUntil *time.Time `json:"refund_until,omitempty"`
}

func giftStatus(c ordersdb.OrdersGiftCard) string {
	if c.Status == "active" && !time.Now().Before(*c.ExpiresAt) {
		return "expired"
	}
	return c.Status
}

func (s *Service) giftView(c ordersdb.OrdersGiftCard) GiftCard {
	v := GiftCard{ID: c.ID, AmountPaise: c.AmountPaise, ToName: c.ToName, FromName: c.FromName, Message: c.Message, Status: giftStatus(c),
		BoughtAt: c.PaidAt, ExpiresAt: c.ExpiresAt}
	if v.Status == "active" {
		v.Code = s.giftCode(c.ID)
		// After the #, so the code stays out of server logs.
		v.URL = s.webURL + "/gift#" + v.Code
		if until := c.PaidAt.AddDate(0, 0, giftRefundDays); time.Now().Before(until) {
			v.RefundUntil = &until
		}
	}
	return v
}

// GiftRequest buys a card.
type GiftRequest struct {
	AmountPaise    int64  `json:"amount_paise"`
	ToName         string `json:"to_name"`
	FromName       string `json:"from_name"`
	Message        string `json:"message"`
	IdempotencyKey string `json:"idempotency_key"`
	ReturnURL      string `json:"return_url"`
}

func (r *GiftRequest) clean() error {
	r.ToName, r.FromName, r.Message = strings.TrimSpace(r.ToName), strings.TrimSpace(r.FromName), strings.TrimSpace(r.Message)
	f := map[string]string{}
	if r.AmountPaise < giftMinPaise || r.AmountPaise > giftMaxPaise || r.AmountPaise%100 != 0 {
		f["amount_paise"] = "whole rupees, from ₹100 to ₹10,000"
	}
	if utf8.RuneCountInString(r.ToName) > 60 {
		f["to_name"] = "up to 60 characters"
	}
	if utf8.RuneCountInString(r.FromName) > 60 {
		f["from_name"] = "up to 60 characters"
	}
	if utf8.RuneCountInString(r.Message) > 200 {
		f["message"] = "up to 200 characters"
	}
	if k := len(r.IdempotencyKey); k < 8 || k > 64 {
		f["idempotency_key"] = "8 to 64 characters"
	}
	if len(f) > 0 {
		return fieldsErr(f)
	}
	return nil
}

// GiftBought is the answer to buying: a page to pay on, or the card.
type GiftBought struct {
	CheckoutURL string   `json:"checkout_url,omitempty"`
	Card        GiftCard `json:"card"`
}

// BuyGiftCard opens a payment for a card. Repeating it with the same key
// never makes two cards; a card not paid yet gets a fresh payment.
func (s *Service) BuyGiftCard(ctx context.Context, buyer uuid.UUID, r GiftRequest) (*GiftBought, error) {
	if err := r.clean(); err != nil {
		return nil, err
	}
	var c ordersdb.OrdersGiftCard
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		q := s.q.WithTx(tx)
		if err := q.LockCustomer(ctx, buyer); err != nil {
			return err
		}
		var err error
		c, err = q.GiftCardByKey(ctx, ordersdb.GiftCardByKeyParams{BuyerID: buyer, IdempotencyKey: r.IdempotencyKey})
		if err == nil || !errors.Is(err, pgx.ErrNoRows) {
			return err
		}
		bought, err := q.GiftCardsBought(ctx, ordersdb.GiftCardsBoughtParams{BuyerID: buyer, Since: time.Now().Add(-24 * time.Hour)})
		if err != nil {
			return err
		}
		if bought+r.AmountPaise > giftDailyPaise {
			return errGiftLimit
		}
		id := uuid.New()
		c, err = q.CreateGiftCard(ctx, ordersdb.CreateGiftCardParams{ID: id, BuyerID: buyer, AmountPaise: r.AmountPaise, ToName: r.ToName,
			FromName: r.FromName, Message: r.Message, CodeHash: giftHash(s.giftCode(id)), IdempotencyKey: r.IdempotencyKey})
		return err
	})
	if err != nil {
		return nil, err
	}
	out := &GiftBought{Card: s.giftView(c)}
	if c.Status == "pending" {
		co, err := s.pay.Start(ctx, payments.ForGiftCard, c.ID, buyer, c.AmountPaise, withParam(r.ReturnURL, "bought", c.ID.String()))
		if errors.Is(err, payments.ErrBadReturn) {
			return nil, invalid("return_url is not an app link we can send people back to")
		}
		if err != nil {
			return nil, err
		}
		out.CheckoutURL = co.URL
	}
	return out, nil
}

// giftPaid makes a paid card usable (PurchasePaid).
func (s *Service) giftPaid(ctx context.Context, q *ordersdb.Queries, id uuid.UUID, amountPaise int64) error {
	c, err := q.GetGiftCard(ctx, id)
	if err != nil {
		return err
	}
	if c.AmountPaise != amountPaise {
		return errors.New("orders: paid amount differs from the gift card")
	}
	c, err = q.ActivateGiftCard(ctx, ordersdb.ActivateGiftCardParams{ID: id, ExpiresAt: ptr(time.Now().AddDate(0, giftMonths, 0))})
	if errors.Is(err, pgx.ErrNoRows) {
		return payments.ErrNotWaiting
	}
	if err != nil {
		return err
	}
	return giftEvent(ctx, q, "paid", c, c.BuyerID)
}

func giftEvent(ctx context.Context, q *ordersdb.Queries, event string, c ordersdb.OrdersGiftCard, customer uuid.UUID) error {
	return purchaseEvent(ctx, q, PurchaseEvent{Event: event, Kind: payments.ForGiftCard, ID: c.ID, CustomerID: customer,
		AmountPaise: c.AmountPaise, Method: "online", RefundTo: payments.ToSource, Name: c.ToName, EndsAt: c.ExpiresAt})
}

func (s *Service) ownGift(ctx context.Context, buyer, id uuid.UUID) (ordersdb.OrdersGiftCard, error) {
	c, err := s.q.GetGiftCard(ctx, id)
	if errors.Is(err, pgx.ErrNoRows) || err == nil && c.BuyerID != buyer {
		return c, errGiftNotFound
	}
	return c, err
}

// CheckGiftCard asks the gateway about a card, for when the buyer comes back
// before the webhook.
func (s *Service) CheckGiftCard(ctx context.Context, buyer, id uuid.UUID) (*GiftCard, error) {
	c, err := s.ownGift(ctx, buyer, id)
	if err != nil {
		return nil, err
	}
	if c.Status == "pending" {
		if err := s.pay.Check(ctx, id); err != nil {
			return nil, err
		}
		if c, err = s.ownGift(ctx, buyer, id); err != nil {
			return nil, err
		}
	}
	return ptr(s.giftView(c)), nil
}

// GiftCards are the cards a customer bought, newest first.
func (s *Service) GiftCards(ctx context.Context, buyer uuid.UUID) ([]GiftCard, error) {
	rows, err := s.q.ListGiftCards(ctx, buyer)
	out := make([]GiftCard, len(rows))
	for i, r := range rows {
		out[i] = s.giftView(r)
	}
	return out, err
}

// CancelGiftCard takes back an unused card in the first week; the money goes
// back to where it was paid from.
func (s *Service) CancelGiftCard(ctx context.Context, buyer, id uuid.UUID) (*GiftCard, error) {
	var c ordersdb.OrdersGiftCard
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		q := s.q.WithTx(tx)
		var err error
		c, err = q.LockGiftCard(ctx, id)
		if errors.Is(err, pgx.ErrNoRows) || err == nil && (c.BuyerID != buyer || c.Status == "pending") {
			return errGiftNotFound
		}
		if err != nil || c.Status == "cancelled" { // a repeat
			return err
		}
		if giftStatus(c) == "redeemed" {
			return errGiftUsed
		}
		if s.giftView(c).RefundUntil == nil {
			return errGiftNoRefund
		}
		if _, err := s.pay.RefundPurchase(ctx, tx, payments.ForGiftCard, id, buyer, c.AmountPaise, "online", payments.ToSource, "Gift card taken back"); err != nil {
			return err
		}
		if c, err = q.CloseGiftCard(ctx, ordersdb.CloseGiftCardParams{ID: id, Status: "cancelled"}); err != nil {
			return err
		}
		return giftEvent(ctx, q, "refunded", c, buyer)
	})
	if err != nil {
		return nil, err
	}
	s.pay.Kick()
	return ptr(s.giftView(c)), nil
}

// GiftLook is a card as the person who got it sees it.
type GiftLook struct {
	AmountPaise int64      `json:"amount_paise"`
	ToName      string     `json:"to_name"`
	FromName    string     `json:"from_name"`
	Message     string     `json:"message"`
	Status      string     `json:"status"`
	ExpiresAt   *time.Time `json:"expires_at,omitempty"`
}

// LookAtGift shows a card to whoever holds its code. The code has about 74
// random bits, so it can't be guessed.
func (s *Service) LookAtGift(ctx context.Context, code string) (*GiftLook, error) {
	c, err := s.q.GiftCardByHash(ctx, giftHash(cleanCode(code)))
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, errGiftNotFound
	}
	if err != nil {
		return nil, err
	}
	return &GiftLook{AmountPaise: c.AmountPaise, ToName: c.ToName, FromName: c.FromName, Message: c.Message, Status: giftStatus(c), ExpiresAt: c.ExpiresAt}, nil
}

// GiftRedeemed is the answer to redeeming.
type GiftRedeemed struct {
	AmountPaise  int64 `json:"amount_paise"`
	BalancePaise int64 `json:"balance_paise"`
}

// RedeemGift puts a card's whole value in the customer's wallet, once.
func (s *Service) RedeemGift(ctx context.Context, customer uuid.UUID, code string) (*GiftRedeemed, error) {
	var c ordersdb.OrdersGiftCard
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		q := s.q.WithTx(tx)
		var err error
		c, err = q.LockGiftCardByHash(ctx, giftHash(cleanCode(code)))
		if errors.Is(err, pgx.ErrNoRows) {
			return errGiftNotFound
		}
		if err != nil {
			return err
		}
		switch giftStatus(c) {
		case "redeemed":
			if c.RedeemedBy.UUID == customer {
				return nil // pressed twice
			}
			return errGiftUsed
		case "cancelled":
			return errGiftBack
		case "expired":
			return errGiftExpired
		}
		if c, err = q.CloseGiftCard(ctx, ordersdb.CloseGiftCardParams{ID: c.ID, Status: "redeemed", RedeemedBy: uuid.NullUUID{UUID: customer, Valid: true}}); err != nil {
			return err
		}
		note := ""
		if c.FromName != "" {
			note = "From " + c.FromName
		}
		if err := s.pay.Credit(ctx, tx, customer, payments.ForGiftCard, c.ID, c.AmountPaise, note); err != nil {
			return err
		}
		return giftEvent(ctx, q, "redeemed", c, customer)
	})
	if err != nil {
		return nil, err
	}
	bal, err := s.pay.Balance(ctx, customer)
	return &GiftRedeemed{AmountPaise: c.AmountPaise, BalancePaise: bal}, err
}

// TidyGiftCards expires cards whose year is over and reminds buyers of unused
// ones a month before.
func (s *Service) TidyGiftCards(ctx context.Context) error {
	return pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		q := s.q.WithTx(tx)
		over, err := q.ExpireGiftCards(ctx)
		if err != nil {
			return err
		}
		for _, c := range over {
			if err := giftEvent(ctx, q, "expired", c, c.BuyerID); err != nil {
				return err
			}
		}
		soon, err := q.ClaimEndingGiftCards(ctx)
		if err != nil {
			return err
		}
		for _, c := range soon {
			if err := giftEvent(ctx, q, "ending", c, c.BuyerID); err != nil {
				return err
			}
		}
		return nil
	})
}

// ---------- admin ----------

// AdminGift is a card in the admin list. No names, message or code.
type AdminGift struct {
	ID          uuid.UUID  `json:"id"`
	AmountPaise int64      `json:"amount_paise"`
	Status      string     `json:"status"`
	BoughtAt    *time.Time `json:"bought_at"`
	ExpiresAt   *time.Time `json:"expires_at"`
	ClosedAt    *time.Time `json:"closed_at,omitempty"`
	BuyerID     uuid.UUID  `json:"buyer_id"`
	RedeemedBy  *uuid.UUID `json:"redeemed_by,omitempty"`
}

// AdminGifts is a page of cards and what unused ones still owe.
type AdminGifts struct {
	UnusedCards int32       `json:"unused_cards"`
	UnusedPaise int64       `json:"unused_paise"`
	Cards       []AdminGift `json:"cards"`
	HasMore     bool        `json:"has_more"`
}

// AdminGiftCards lists cards for support and finance.
func (s *Service) AdminGiftCards(ctx context.Context, status string, p httpx.Page) (*AdminGifts, error) {
	switch status {
	case "", "active", "redeemed", "cancelled", "expired":
	default:
		return nil, invalid("unknown status")
	}
	t, err := s.q.GiftCardTotals(ctx)
	if err != nil {
		return nil, err
	}
	rows, err := s.q.AdminGiftCards(ctx, ordersdb.AdminGiftCardsParams{Status: pgtype.Text{String: status, Valid: status != ""},
		Lim: int32(p.Limit + 1), Off: int32(p.Offset)})
	if err != nil {
		return nil, err
	}
	out := &AdminGifts{UnusedCards: t.Cards, UnusedPaise: t.Paise, Cards: []AdminGift{}}
	rows, out.HasMore = httpx.Trim(rows, p)
	for _, r := range rows {
		g := AdminGift{ID: r.ID, AmountPaise: r.AmountPaise, Status: r.Status, BoughtAt: r.PaidAt, ExpiresAt: r.ExpiresAt, ClosedAt: r.ClosedAt, BuyerID: r.BuyerID}
		if r.RedeemedBy.Valid {
			g.RedeemedBy = &r.RedeemedBy.UUID
		}
		out.Cards = append(out.Cards, g)
	}
	return out, nil
}

// ---------- HTTP ----------

func (h *Handler) giftRoutes(r chi.Router) {
	type codeIn struct {
		Code string `json:"code"`
	}
	// A POST, so the code isn't written to access logs.
	r.Post("/v1/gift-cards/look", func(w http.ResponseWriter, r *http.Request) {
		var in codeIn
		if !decode(w, r, &in) {
			return
		}
		out, err := h.svc.LookAtGift(r.Context(), in.Code)
		h.reply(w, http.StatusOK, out, err)
	})
	r.Group(func(r chi.Router) {
		r.Use(h.verifier.Middleware(auth.RoleCustomer))
		r.Get("/v1/gift-cards", func(w http.ResponseWriter, r *http.Request) {
			cards, err := h.svc.GiftCards(r.Context(), customerID(r))
			w.Header().Set("Cache-Control", "no-store")
			h.reply(w, http.StatusOK, map[string]any{"cards": cards}, err)
		})
		r.Post("/v1/gift-cards", func(w http.ResponseWriter, r *http.Request) {
			var in GiftRequest
			if !decode(w, r, &in) {
				return
			}
			out, err := h.svc.BuyGiftCard(r.Context(), customerID(r), in)
			h.reply(w, http.StatusOK, out, err)
		})
		r.Post("/v1/gift-cards/redeem", func(w http.ResponseWriter, r *http.Request) {
			var in codeIn
			if !decode(w, r, &in) {
				return
			}
			out, err := h.svc.RedeemGift(r.Context(), customerID(r), in.Code)
			h.reply(w, http.StatusOK, out, err)
		})
		one := func(do func(context.Context, uuid.UUID, uuid.UUID) (*GiftCard, error)) http.HandlerFunc {
			return func(w http.ResponseWriter, r *http.Request) {
				id, ok := pathID(w, r, "id")
				if !ok {
					return
				}
				out, err := do(r.Context(), customerID(r), id)
				h.reply(w, http.StatusOK, out, err)
			}
		}
		r.Post("/v1/gift-cards/{id}/check", one(h.svc.CheckGiftCard))
		r.Post("/v1/gift-cards/{id}/cancel", one(h.svc.CancelGiftCard))
	})
	r.Group(func(r chi.Router) {
		r.Use(h.verifier.Staff())
		r.Get("/v1/admin/gift-cards", func(w http.ResponseWriter, r *http.Request) {
			p, ok := httpx.ReadPage(w, r)
			if !ok {
				return
			}
			out, err := h.svc.AdminGiftCards(r.Context(), r.URL.Query().Get("status"), p)
			h.reply(w, http.StatusOK, out, err)
		})
	})
}
