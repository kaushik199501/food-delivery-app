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
	"github.com/kaushik199501/food-delivery-app/backend/internal/platform/settings"
)

// Self-serve offers (#45). An owner makes coupons for their own outlet and
// pays for them out of its payout, exactly like a restaurant-funded coupon
// made by our team: same checks in the cart, same ledger split. The platform
// sets the limits. What an offer gives can't change once it is made, so its
// results always describe one offer; owners can end, extend or pause it.

// OfferLimits is the orders settings row "restaurant_offers".
type OfferLimits struct {
	Enabled     bool  `json:"enabled"`
	MaxPercent  int64 `json:"max_percent"`
	MaxOffPaise int64 `json:"max_off_paise"` // most one order can get off
	MaxLive     int32 `json:"max_live"`      // offers running or planned at once, per outlet
	MaxDays     int   `json:"max_days"`
}

// DefaultOfferLimits apply until our team saves others.
func DefaultOfferLimits() OfferLimits {
	return OfferLimits{Enabled: true, MaxPercent: 60, MaxOffPaise: 30000, MaxLive: 5, MaxDays: 60}
}

// Validate keeps the limits inside what the coupon engine takes.
func (l OfferLimits) Validate() error {
	switch {
	case l.MaxPercent < 5 || l.MaxPercent > 100:
		return fmt.Errorf("%w: the highest percent must be 5 to 100", settings.ErrInvalid)
	case l.MaxOffPaise < 1000 || l.MaxOffPaise > maxCouponPaise:
		return fmt.Errorf("%w: the most off one order must be ₹10 to ₹%d", settings.ErrInvalid, maxCouponPaise/100)
	case l.MaxLive < 1 || l.MaxLive > 20:
		return fmt.Errorf("%w: 1 to 20 offers at once", settings.ErrInvalid)
	case l.MaxDays < 1 || l.MaxDays > 365:
		return fmt.Errorf("%w: an offer can run 1 to 365 days", settings.ErrInvalid)
	}
	return nil
}

// OwnOffer is a coupon with what it brought in. Money and orders count
// delivered orders only.
type OwnOffer struct {
	Coupon
	Delivered    int32 `json:"delivered"`
	SalesPaise   int64 `json:"sales_paise"` // food sold with it, after the discount
	NewCustomers int32 `json:"new_customers"`
}

// OwnOffers is the dashboard's page.
type OwnOffers struct {
	Limits OfferLimits `json:"limits"`
	Offers []OwnOffer  `json:"offers"`
}

// NewOffer is what the owner fills in.
type NewOffer struct {
	Code             string     `json:"code"`
	Title            string     `json:"title"`
	Kind             string     `json:"kind"` // percent, flat
	Value            int64      `json:"value"`
	MaxDiscountPaise int64      `json:"max_discount_paise"`
	MinOrderPaise    int64      `json:"min_order_paise"`
	NewHereOnly      bool       `json:"new_here_only"`
	PerUserLimit     int32      `json:"per_user_limit"`
	TotalLimit       *int32     `json:"total_limit"`
	StartsAt         *time.Time `json:"starts_at"`
	EndsAt           *time.Time `json:"ends_at"`
}

// OfferChange pauses, resumes, extends or ends an offer.
type OfferChange struct {
	IsActive   bool       `json:"is_active"`
	EndsAt     *time.Time `json:"ends_at"`
	TotalLimit *int32     `json:"total_limit"`
}

func ownOfferView(c ordersdb.OrdersCoupon, r ordersdb.ListRestaurantOffersRow, now time.Time) OwnOffer {
	return OwnOffer{Coupon: couponView(c, r.Uses, r.DiscountPaise, now),
		Delivered: r.Delivered, SalesPaise: r.SalesPaise, NewCustomers: r.NewCustomers}
}

// RestaurantOffers lists one outlet's offers with their results (owner).
func (s *Service) RestaurantOffers(ctx context.Context, c *auth.Claims, restaurantID uuid.UUID) (*OwnOffers, error) {
	if !c.HasScoped(auth.RoleRestaurantOwner, restaurantID) {
		return nil, errForbidden
	}
	rows, err := s.q.ListRestaurantOffers(ctx, restaurantID)
	if err != nil {
		return nil, err
	}
	now := time.Now()
	out := &OwnOffers{Limits: s.ownOffers.Get(ctx), Offers: make([]OwnOffer, len(rows))}
	for i, r := range rows {
		out.Offers[i] = ownOfferView(r.OrdersCoupon, r, now)
	}
	return out, nil
}

// withinLimits adds what the platform's limits don't allow to the field errors.
func (l OfferLimits) withinLimits(f map[string]string, kind string, value, maxOff int64, starts *time.Time, ends *time.Time, now time.Time) {
	switch kind {
	case "percent":
		if value > l.MaxPercent*100 {
			f["value"] = fmt.Sprintf("at most %d%%", l.MaxPercent)
		}
		if maxOff < 1000 || maxOff > l.MaxOffPaise {
			f["max_discount_paise"] = fmt.Sprintf("between ₹10 and ₹%d", l.MaxOffPaise/100)
		}
	case "flat":
		if value > l.MaxOffPaise {
			f["value"] = fmt.Sprintf("at most ₹%d", l.MaxOffPaise/100)
		}
	}
	from := now
	if starts != nil && starts.After(now) {
		from = *starts
	}
	if ends == nil || !ends.After(from) {
		f["ends_at"] = "must be later than now and the start"
	} else if ends.After(from.AddDate(0, 0, l.MaxDays+1)) { // the last day runs to midnight
		f["ends_at"] = fmt.Sprintf("an offer can run %d days at most", l.MaxDays)
	}
}

// CreateRestaurantOffer makes a coupon the outlet pays for (owner).
func (s *Service) CreateRestaurantOffer(ctx context.Context, c *auth.Claims, restaurantID uuid.UUID, in NewOffer) (*OwnOffer, error) {
	if !c.HasScoped(auth.RoleRestaurantOwner, restaurantID) {
		return nil, errForbidden
	}
	l := s.ownOffers.Get(ctx)
	if !l.Enabled {
		return nil, newErr(http.StatusConflict, "offers_off", "new offers are switched off for now")
	}
	ci := CouponInput{Code: in.Code, Title: in.Title, Kind: in.Kind, Value: in.Value, MaxDiscountPaise: in.MaxDiscountPaise,
		MinOrderPaise: in.MinOrderPaise, FundedBy: "restaurant", RestaurantID: &restaurantID, PerUserLimit: in.PerUserLimit,
		TotalLimit: in.TotalLimit, StartsAt: in.StartsAt, EndsAt: in.EndsAt}
	f := ci.clean()
	if f == nil {
		f = map[string]string{}
	}
	if ci.Kind == "flat" {
		ci.MaxDiscountPaise = 0
	}
	if ci.Kind == "free_delivery" { // the platform's to give
		f["kind"] = "pick percent off or amount off"
	}
	if reviewProblem(ci.Title) != "" {
		f["title"] = "no phone numbers, links or rude words"
	}
	l.withinLimits(f, ci.Kind, ci.Value, ci.MaxDiscountPaise, ci.StartsAt, ci.EndsAt, time.Now())
	if in.NewHereOnly {
		ci.PerUserLimit = 1
	}
	if len(f) > 0 {
		return nil, fieldsErr(f)
	}
	by, _ := c.UserID()
	var row ordersdb.OrdersCoupon
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		q := s.q.WithTx(tx)
		if err := roomForOffer(ctx, q, l, restaurantID, uuid.Nil); err != nil {
			return err
		}
		var err error
		row, err = q.CreateRestaurantOffer(ctx, ordersdb.CreateRestaurantOfferParams{
			Code: ci.Code, Title: ci.Title, Kind: ci.Kind, Value: ci.Value, MaxDiscountPaise: ci.MaxDiscountPaise,
			MinOrderPaise: ci.MinOrderPaise, RestaurantID: nullID(&restaurantID), PerUserLimit: ci.PerUserLimit,
			TotalLimit: nullInt(ci.TotalLimit), NewHereOnly: in.NewHereOnly, StartsAt: ci.StartsAt, EndsAt: ci.EndsAt,
			CreatedBy: uuid.NullUUID{UUID: by, Valid: by != uuid.Nil},
		})
		return err
	})
	if isUniqueViolation(err) {
		return nil, fieldsErr(map[string]string{"code": "this code is taken; try another"})
	}
	if err != nil {
		return nil, err
	}
	s.dropBadges()
	v := ownOfferView(row, ordersdb.ListRestaurantOffersRow{}, time.Now())
	return &v, nil
}

func roomForOffer(ctx context.Context, q *ordersdb.Queries, l OfferLimits, restaurantID, except uuid.UUID) error {
	if err := q.LockRestaurantOffers(ctx, restaurantID); err != nil {
		return err
	}
	n, err := q.CountLiveRestaurantOffers(ctx, ordersdb.CountLiveRestaurantOffersParams{RestaurantID: nullID(&restaurantID), ExceptID: except})
	if err != nil {
		return err
	}
	if n >= l.MaxLive {
		return newErr(http.StatusConflict, "too_many_offers", fmt.Sprintf("you can run %d offers at once; pause or end one first", l.MaxLive))
	}
	return nil
}

// ChangeRestaurantOffer pauses, resumes, extends or ends an offer the
// restaurant made itself (owner).
func (s *Service) ChangeRestaurantOffer(ctx context.Context, c *auth.Claims, restaurantID, id uuid.UUID, in OfferChange) error {
	if !c.HasScoped(auth.RoleRestaurantOwner, restaurantID) {
		return errForbidden
	}
	l := s.ownOffers.Get(ctx)
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		q := s.q.WithTx(tx)
		cur, err := q.LockCoupon(ctx, id)
		if errors.Is(err, pgx.ErrNoRows) || (err == nil && (!cur.SelfServe || cur.RestaurantID.UUID != restaurantID)) {
			return newErr(http.StatusNotFound, "not_found", "offer not found")
		}
		if err != nil {
			return err
		}
		if in.TotalLimit != nil && (*in.TotalLimit < 1 || *in.TotalLimit > maxCouponUsesTotal) {
			return fieldsErr(map[string]string{"total_limit": "at least 1, or leave empty"})
		}
		if in.IsActive { // pausing is always allowed; running has to fit today's limits
			if cur.Stopped {
				return newErr(http.StatusConflict, "offer_stopped", "our team stopped this offer; ask support")
			}
			f := map[string]string{}
			l.withinLimits(f, cur.Kind, cur.Value, cur.MaxDiscountPaise, cur.StartsAt, in.EndsAt, time.Now())
			if len(f) > 0 {
				return fieldsErr(f)
			}
			if !l.Enabled && !cur.IsActive {
				return newErr(http.StatusConflict, "offers_off", "new offers are switched off for now")
			}
			if err := roomForOffer(ctx, q, l, restaurantID, id); err != nil {
				return err
			}
		}
		_, err = q.ChangeRestaurantOffer(ctx, ordersdb.ChangeRestaurantOfferParams{ID: id, IsActive: in.IsActive, EndsAt: in.EndsAt, TotalLimit: nullInt(in.TotalLimit)})
		return err
	})
	if err == nil {
		s.dropBadges()
	}
	return err
}

// OfferLimits returns the limits (staff).
func (s *Service) OfferLimits(ctx context.Context) OfferLimits { return s.ownOffers.Get(ctx) }

// SetOfferLimits saves them. Offers already running keep going.
func (s *Service) SetOfferLimits(ctx context.Context, l OfferLimits, by uuid.UUID) (OfferLimits, error) {
	err := s.ownOffers.Put(ctx, l, by)
	if errors.Is(err, settings.ErrInvalid) {
		return l, invalid(strings.TrimPrefix(err.Error(), settings.ErrInvalid.Error()+": "))
	}
	return l, err
}

func (h *Handler) ownOfferRoutes(r chi.Router) {
	claims := func(r *http.Request) *auth.Claims { c, _ := auth.FromContext(r.Context()); return c }
	r.Group(func(r chi.Router) {
		r.Use(h.verifier.Middleware(auth.RoleRestaurantOwner))
		r.Get("/v1/restaurants/{restaurantID}/offers", func(w http.ResponseWriter, r *http.Request) {
			id, ok := pathID(w, r, "restaurantID")
			if !ok {
				return
			}
			out, err := h.svc.RestaurantOffers(r.Context(), claims(r), id)
			h.reply(w, http.StatusOK, out, err)
		})
		r.Post("/v1/restaurants/{restaurantID}/offers", func(w http.ResponseWriter, r *http.Request) {
			id, ok := pathID(w, r, "restaurantID")
			var in NewOffer
			if !ok || !decode(w, r, &in) {
				return
			}
			out, err := h.svc.CreateRestaurantOffer(r.Context(), claims(r), id, in)
			h.reply(w, http.StatusCreated, out, err)
		})
		r.Put("/v1/restaurants/{restaurantID}/offers/{offerID}", func(w http.ResponseWriter, r *http.Request) {
			id, ok := pathID(w, r, "restaurantID")
			if !ok {
				return
			}
			offer, ok := pathID(w, r, "offerID")
			var in OfferChange
			if !ok || !decode(w, r, &in) {
				return
			}
			if err := h.svc.ChangeRestaurantOffer(r.Context(), claims(r), id, offer, in); err != nil {
				h.reply(w, 0, nil, err)
				return
			}
			w.WriteHeader(http.StatusNoContent)
		})
	})
	r.Group(func(r chi.Router) {
		r.Use(h.verifier.Staff())
		r.Get("/v1/admin/coupons/limits", func(w http.ResponseWriter, r *http.Request) {
			h.reply(w, http.StatusOK, h.svc.OfferLimits(r.Context()), nil)
		})
		r.Put("/v1/admin/coupons/limits", func(w http.ResponseWriter, r *http.Request) {
			var in OfferLimits
			if !decode(w, r, &in) {
				return
			}
			out, err := h.svc.SetOfferLimits(r.Context(), in, customerID(r))
			h.reply(w, http.StatusOK, out, err)
		})
	})
}
