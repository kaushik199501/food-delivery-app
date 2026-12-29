package orders

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/kaushik199501/food-delivery-app/backend/internal/orders/ordersdb"
	"github.com/kaushik199501/food-delivery-app/backend/internal/platform/auth"
	"github.com/kaushik199501/food-delivery-app/backend/internal/platform/httpx"
	"github.com/kaushik199501/food-delivery-app/backend/internal/platform/settings"
)

// Referral programme (#41). A new customer uses a friend's code before their
// first order; when their first big enough order is delivered, both get
// wallet credit. The amounts are copied when the code is used, so changing
// the rules never changes a promise already made.

// ReferralRules are the marketing team's settings (orders settings row "referral").
type ReferralRules struct {
	Enabled       bool  `json:"enabled"`
	FriendPaise   int64 `json:"friend_paise"`   // the new customer gets
	ReferrerPaise int64 `json:"referrer_paise"` // the one who invited gets
	MinOrderPaise int64 `json:"min_order_paise"`
	// ValidDays the friend has to have that order delivered.
	ValidDays int `json:"valid_days"`
	// MonthlyLimit is how many friends pay a referrer in a calendar month.
	// Past it friends still get theirs.
	MonthlyLimit int `json:"monthly_limit"`
}

// DefaultReferralRules apply until marketing saves others.
func DefaultReferralRules() ReferralRules {
	return ReferralRules{Enabled: true, FriendPaise: 7500, ReferrerPaise: 7500, MinOrderPaise: 19900, ValidDays: 30, MonthlyLimit: 10}
}

// Validate keeps the rules sensible.
func (r ReferralRules) Validate() error {
	switch {
	case r.FriendPaise < 0 || r.FriendPaise > 50000 || r.ReferrerPaise < 0 || r.ReferrerPaise > 50000:
		return fmt.Errorf("%w: a reward must be ₹0 to ₹500", settings.ErrInvalid)
	case r.Enabled && r.FriendPaise+r.ReferrerPaise == 0:
		return fmt.Errorf("%w: at least one side needs a reward", settings.ErrInvalid)
	case r.MinOrderPaise < 0 || r.MinOrderPaise > maxCouponMinOrder:
		return fmt.Errorf("%w: the order must be ₹0 to ₹5,000", settings.ErrInvalid)
	case r.ValidDays < 1 || r.ValidDays > 180:
		return fmt.Errorf("%w: friends must get 1 to 180 days", settings.ErrInvalid)
	case r.MonthlyLimit < 1 || r.MonthlyLimit > 100:
		return fmt.Errorf("%w: the monthly limit must be 1 to 100 friends", settings.ErrInvalid)
	}
	return nil
}

var (
	errNoReferral      = newErr(http.StatusNotFound, "referral_not_found", "we don't know this code; check it with your friend")
	errReferralOff     = newErr(http.StatusConflict, "referral_off", "invites aren't running right now")
	errReferralSelf    = newErr(http.StatusConflict, "referral_self", "that's your own code; share it with a friend")
	errReferralNotNew  = newErr(http.StatusConflict, "referral_not_new", "invite codes are for new customers, before their first order")
	errReferralAlready = newErr(http.StatusConflict, "referral_already", "you've already used an invite code")
)

// ReferralFriend is one friend who used the customer's code. Who they are stays private.
type ReferralFriend struct {
	JoinedAt    time.Time `json:"joined_at"`
	Status      string    `json:"status"` // waiting, rewarded, expired, refused
	RewardPaise int64     `json:"reward_paise"`
}

// ReferralClaim is the invite the customer used.
type ReferralClaim struct {
	Status        string    `json:"status"`
	RewardPaise   int64     `json:"reward_paise"`
	MinOrderPaise int64     `json:"min_order_paise"`
	ExpiresAt     time.Time `json:"expires_at"`
}

// Referral is the customer's invite page.
type Referral struct {
	Rules       ReferralRules    `json:"rules"`
	Code        string           `json:"code"`
	URL         string           `json:"url"`
	EarnedPaise int64            `json:"earned_paise"`
	ThisMonth   int32            `json:"this_month"`
	Friends     []ReferralFriend `json:"friends"`
	// CanUseCode: they haven't ordered or used a code yet.
	CanUseCode bool           `json:"can_use_code"`
	Claim      *ReferralClaim `json:"claim,omitempty"`
}

func referralStatus(r ordersdb.OrdersReferral) string {
	if r.Status == "waiting" && time.Now().After(r.ExpiresAt) {
		return "expired"
	}
	return r.Status
}

// referralCode returns the customer's code, making it the first time.
func (s *Service) referralCode(ctx context.Context, customerID uuid.UUID) (string, error) {
	for range 5 {
		code, err := s.q.GetReferralCode(ctx, customerID)
		if err == nil || !errors.Is(err, pgx.ErrNoRows) {
			return code, err
		}
		if code, err = randomString(codeAlphabet, 7); err != nil {
			return "", err
		}
		if err := s.q.CreateReferralCode(ctx, ordersdb.CreateReferralCodeParams{CustomerID: customerID, Code: code}); err != nil {
			return "", err
		}
	}
	return "", errors.New("orders: no free referral code")
}

// Referral is what the customer's invite page shows.
func (s *Service) Referral(ctx context.Context, customerID uuid.UUID) (*Referral, error) {
	out := &Referral{Rules: s.referral.Get(ctx), Friends: []ReferralFriend{}}
	var err error
	if out.Code, err = s.referralCode(ctx, customerID); err != nil {
		return nil, err
	}
	out.URL = s.webURL + "/r/" + out.Code
	friends, err := s.q.ListReferrals(ctx, customerID)
	if err != nil {
		return nil, err
	}
	for _, f := range friends {
		v := ReferralFriend{JoinedAt: f.CreatedAt, Status: referralStatus(f), RewardPaise: f.ReferrerPaise}
		if f.Status == "rewarded" {
			v.RewardPaise = f.ReferrerGotPaise
		}
		out.Friends = append(out.Friends, v)
	}
	totals, err := s.q.ReferralTotals(ctx, ordersdb.ReferralTotalsParams{ReferrerID: customerID, Since: ptr(monthStart(time.Now()))})
	if err != nil {
		return nil, err
	}
	out.EarnedPaise, out.ThisMonth = totals.EarnedPaise, totals.SinceCount
	mine, err := s.q.GetReferral(ctx, customerID)
	if err == nil {
		out.Claim = &ReferralClaim{Status: referralStatus(mine), RewardPaise: mine.FriendPaise, MinOrderPaise: mine.MinOrderPaise, ExpiresAt: mine.ExpiresAt}
		return out, nil
	}
	if !errors.Is(err, pgx.ErrNoRows) {
		return nil, err
	}
	ordered, err := s.q.HasOrdered(ctx, customerID)
	out.CanUseCode = out.Rules.Enabled && !ordered
	return out, err
}

func cleanCode(s string) string {
	return strings.ToUpper(strings.NewReplacer(" ", "", "-", "").Replace(s))
}

// ReferralOffer is what a code gives, for the page behind an invite link.
func (s *Service) ReferralOffer(ctx context.Context, code string) (*ReferralRules, error) {
	rules := s.referral.Get(ctx)
	if !rules.Enabled {
		return nil, errReferralOff
	}
	if _, err := s.q.ReferralCodeOwner(ctx, cleanCode(code)); errors.Is(err, pgx.ErrNoRows) {
		return nil, errNoReferral
	} else if err != nil {
		return nil, err
	}
	return &rules, nil
}

// UseReferral joins a new customer to the friend who invited them.
func (s *Service) UseReferral(ctx context.Context, customerID uuid.UUID, code string) (*Referral, error) {
	rules := s.referral.Get(ctx)
	if !rules.Enabled {
		return nil, errReferralOff
	}
	referrer, err := s.q.ReferralCodeOwner(ctx, cleanCode(code))
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, errNoReferral
	}
	if err != nil {
		return nil, err
	}
	if referrer == customerID {
		return nil, errReferralSelf
	}
	// Two people can't invite each other.
	if back, err := s.q.GetReferral(ctx, referrer); err == nil && back.ReferrerID == customerID {
		return nil, errReferralNotNew
	} else if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return nil, err
	}
	err = pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		q := s.q.WithTx(tx)
		had, err := q.GetReferral(ctx, customerID)
		if err == nil {
			if had.ReferrerID == referrer {
				return nil // pressed twice
			}
			return errReferralAlready
		}
		if !errors.Is(err, pgx.ErrNoRows) {
			return err
		}
		if ordered, err := q.HasOrdered(ctx, customerID); err != nil {
			return err
		} else if ordered {
			return errReferralNotNew
		}
		_, err = q.CreateReferral(ctx, ordersdb.CreateReferralParams{FriendID: customerID, ReferrerID: referrer, FriendPaise: rules.FriendPaise,
			ReferrerPaise: rules.ReferrerPaise, MinOrderPaise: rules.MinOrderPaise, ExpiresAt: time.Now().AddDate(0, 0, rules.ValidDays)})
		if errors.Is(err, pgx.ErrNoRows) {
			return nil // the other press won
		}
		return err
	})
	if err != nil {
		return nil, err
	}
	return s.Referral(ctx, customerID)
}

// rewardReferral runs in the transaction that delivers an order: a waiting
// invite pays both sides, or is refused when the food went to a door the
// referrer has ordered to. Pick-up orders don't count, since nothing shows
// that a second person is behind them.
func (s *Service) rewardReferral(ctx context.Context, tx pgx.Tx, o ordersdb.OrdersOrder) error {
	q := s.q.WithTx(tx)
	r, err := q.LockReferral(ctx, o.CustomerID)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil
	}
	food := o.ItemsTotalPaise - (o.DiscountPaise - o.DeliveryDiscountPaise)
	if err != nil || referralStatus(r) != "waiting" || o.Fulfilment != Delivery || food < r.MinOrderPaise {
		return err
	}
	same, err := q.SameHome(ctx, ordersdb.SameHomeParams{ReferrerID: r.ReferrerID, Lat: o.DeliveryLat, Lng: o.DeliveryLng, Address: o.DeliveryAddress})
	if err != nil {
		return err
	}
	order := uuid.NullUUID{UUID: o.ID, Valid: true}
	why := ""
	if same {
		why = "same_address"
	} else if why, err = s.sameHands(ctx, q, r); err != nil {
		return err
	}
	if why != "" {
		return q.DecideReferral(ctx, ordersdb.DecideReferralParams{FriendID: r.FriendID, Status: "refused", RefusedFor: why, OrderID: order})
	}
	return s.payReferral(ctx, tx, r, order, uuid.NullUUID{})
}

// sameHands says why an invite looks like one person inviting themselves (#53).
func (s *Service) sameHands(ctx context.Context, q *ordersdb.Queries, r ordersdb.OrdersReferral) (string, error) {
	for _, id := range []uuid.UUID{r.ReferrerID, r.FriendID} {
		if state, err := q.RiskState(ctx, id); err != nil {
			return "", err
		} else if state != "" {
			return "limited_account", nil
		}
	}
	if !s.RiskRules(ctx).PhoneCheck {
		return "", nil
	}
	shared, err := q.SharedPhone(ctx, ordersdb.SharedPhoneParams{One: r.ReferrerID, Other: r.FriendID})
	if err != nil || !shared {
		return "", err
	}
	return "same_phone", nil
}

func (s *Service) payReferral(ctx context.Context, tx pgx.Tx, r ordersdb.OrdersReferral, order, by uuid.NullUUID) error {
	q := s.q.WithTx(tx)
	// One at a time for a referrer, so the monthly limit holds.
	if err := q.LockCustomer(ctx, r.ReferrerID); err != nil {
		return err
	}
	got := r.ReferrerPaise
	if _, err := q.GetReferralCode(ctx, r.ReferrerID); errors.Is(err, pgx.ErrNoRows) {
		got = 0 // they deleted their account
	} else if err != nil {
		return err
	}
	t, err := q.ReferralTotals(ctx, ordersdb.ReferralTotalsParams{ReferrerID: r.ReferrerID, Since: ptr(monthStart(time.Now()))})
	if err != nil {
		return err
	}
	if int(t.SinceCount) >= s.referral.Get(ctx).MonthlyLimit {
		got = 0
	}
	if err := q.DecideReferral(ctx, ordersdb.DecideReferralParams{FriendID: r.FriendID, Status: "rewarded", ReferrerGotPaise: got, OrderID: order, DecidedBy: by}); err != nil {
		return err
	}
	for _, c := range []struct {
		event    string
		id, to   uuid.UUID
		paise    int64
		walletBy string
	}{
		{"joined", r.ID, r.FriendID, r.FriendPaise, "Joined with an invite"},
		{"invited", r.BonusID, r.ReferrerID, got, "A friend you invited ordered"},
	} {
		if c.paise == 0 {
			continue
		}
		if err := s.pay.Credit(ctx, tx, c.to, "referral", c.id, c.paise, c.walletBy); err != nil {
			return err
		}
		if err := purchaseEvent(ctx, q, PurchaseEvent{Event: c.event, Kind: "referral", ID: c.id, CustomerID: c.to, AmountPaise: c.paise, Method: "wallet"}); err != nil {
			return err
		}
	}
	return nil
}

// ---------- admin ----------

// ReferralReport is the admin page: the rules, the last 30 days and refused invites.
type ReferralReport struct {
	Rules ReferralRules `json:"rules"`
	Last  struct {
		Joined        int32 `json:"joined"`
		Rewarded      int32 `json:"rewarded"`
		Refused       int32 `json:"refused"`
		FriendPaise   int64 `json:"friend_paise"`
		ReferrerPaise int64 `json:"referrer_paise"`
	} `json:"last_30_days"`
	Refused []RefusedReferral `json:"refused"`
	HasMore bool              `json:"has_more"`
}

// RefusedReferral is one invite the self-referral check stopped.
type RefusedReferral struct {
	ID         uuid.UUID `json:"id"`
	FriendID   uuid.UUID `json:"friend_id"`
	ReferrerID uuid.UUID `json:"referrer_id"`
	Reason     string    `json:"reason"`
	OrderID    uuid.UUID `json:"order_id"`
	OrderCode  string    `json:"order_code"`
	Paise      int64     `json:"paise"` // what paying it would cost
	At         time.Time `json:"at"`
}

// ReferralReport reads the admin page.
func (s *Service) ReferralReport(ctx context.Context, p httpx.Page) (*ReferralReport, error) {
	out := &ReferralReport{Rules: s.referral.Get(ctx), Refused: []RefusedReferral{}}
	st, err := s.q.ReferralStats(ctx, time.Now().AddDate(0, 0, -30))
	if err != nil {
		return nil, err
	}
	out.Last.Joined, out.Last.Rewarded, out.Last.Refused = st.Joined, st.Rewarded, st.Refused
	out.Last.FriendPaise, out.Last.ReferrerPaise = st.FriendPaise, st.ReferrerPaise
	rows, err := s.q.ListRefusedReferrals(ctx, ordersdb.ListRefusedReferralsParams{Lim: int32(p.Limit + 1), Off: int32(p.Offset)})
	if err != nil {
		return nil, err
	}
	rows, out.HasMore = httpx.Trim(rows, p)
	for _, r := range rows {
		out.Refused = append(out.Refused, RefusedReferral{ID: r.ID, FriendID: r.FriendID, ReferrerID: r.ReferrerID, Reason: r.RefusedFor,
			OrderID: r.OrderID.UUID, OrderCode: r.OrderCode.String, Paise: r.FriendPaise + r.ReferrerPaise, At: *r.DecidedAt})
	}
	return out, nil
}

// SetReferralRules saves new rules; invites already used keep theirs.
func (s *Service) SetReferralRules(ctx context.Context, r ReferralRules, by uuid.UUID) (ReferralRules, error) {
	err := s.referral.Put(ctx, r, by)
	if errors.Is(err, settings.ErrInvalid) {
		return r, invalid(strings.TrimPrefix(err.Error(), settings.ErrInvalid.Error()+": "))
	}
	return r, err
}

// AllowReferral pays an invite the check refused, when a person finds it was
// genuine (flatmates, for example).
func (s *Service) AllowReferral(ctx context.Context, id, by uuid.UUID) error {
	return pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		r, err := s.q.WithTx(tx).LockReferralByID(ctx, id)
		if errors.Is(err, pgx.ErrNoRows) {
			return newErr(http.StatusNotFound, "not_found", "invite not found")
		}
		if err != nil {
			return err
		}
		if r.Status != "refused" {
			return newErr(http.StatusConflict, "not_refused", "this invite isn't refused any more")
		}
		return s.payReferral(ctx, tx, r, uuid.NullUUID{}, uuid.NullUUID{UUID: by, Valid: true})
	})
}

// ---------- HTTP ----------

func (h *Handler) referralRoutes(r chi.Router) {
	r.Get("/v1/referral/offers/{code}", func(w http.ResponseWriter, r *http.Request) {
		out, err := h.svc.ReferralOffer(r.Context(), chi.URLParam(r, "code"))
		h.reply(w, http.StatusOK, out, err)
	})
	r.Group(func(r chi.Router) {
		r.Use(h.verifier.Middleware(auth.RoleCustomer))
		r.Get("/v1/referral", func(w http.ResponseWriter, r *http.Request) {
			out, err := h.svc.Referral(r.Context(), customerID(r))
			h.reply(w, http.StatusOK, out, err)
		})
		r.Post("/v1/referral/use", func(w http.ResponseWriter, r *http.Request) {
			var in struct {
				Code string `json:"code"`
			}
			if !decode(w, r, &in) {
				return
			}
			out, err := h.svc.UseReferral(r.Context(), customerID(r), in.Code)
			h.reply(w, http.StatusOK, out, err)
		})
	})
	r.Group(func(r chi.Router) {
		r.Use(h.verifier.Staff())
		r.Get("/v1/admin/referrals", func(w http.ResponseWriter, r *http.Request) {
			p, ok := httpx.ReadPage(w, r)
			if !ok {
				return
			}
			out, err := h.svc.ReferralReport(r.Context(), p)
			h.reply(w, http.StatusOK, out, err)
		})
		r.Put("/v1/admin/referrals/rules", func(w http.ResponseWriter, r *http.Request) {
			var in ReferralRules
			if !decode(w, r, &in) {
				return
			}
			out, err := h.svc.SetReferralRules(r.Context(), in, customerID(r))
			h.reply(w, http.StatusOK, out, err)
		})
		r.Post("/v1/admin/referrals/{id}/allow", func(w http.ResponseWriter, r *http.Request) {
			id, ok := pathID(w, r, "id")
			if !ok {
				return
			}
			h.reply(w, http.StatusOK, map[string]string{"status": "rewarded"}, h.svc.AllowReferral(r.Context(), id, customerID(r)))
		})
	})
}
