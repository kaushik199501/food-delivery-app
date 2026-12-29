package orders

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/kaushik199501/food-delivery-app/backend/internal/orders/ordersdb"
)

// Coupon problems. The apps translate the code; the message is a fallback.
const (
	CouponNotFound     = "not_found"
	CouponExpired      = "expired"
	CouponNotHere      = "other_restaurant"
	CouponMinOrder     = "min_order"
	CouponUsedUp       = "used_up"
	CouponSoldOut      = "sold_out"
	CouponFirstOrder   = "first_order"
	CouponNewHere      = "new_here"      // only for people new to the restaurant (#45)
	CouponDeliveryOnly = "delivery_only" // free delivery on a pickup order
	CouponUsedHere     = "used_on_phone" // someone else used it from the same phone (#53)
	CouponNotAllowed   = "not_allowed"   // the account is limited after a fraud check (#53)
	CouponMemberBetter = "member_better" // the membership already saves as much
	maxOffersInCart    = 10
	offersCacheFor     = time.Minute
	couponCodePattern  = `^[A-Z0-9]{3,20}$`
	maxCouponPaise     = 50000  // ₹500 off at most for a flat coupon
	maxCouponMinOrder  = 500000 // ₹5,000
	maxCouponUsesTotal = 1000000
)

var couponCode = regexp.MustCompile(couponCodePattern)

// CouponResult says whether the coupon the customer picked applies.
type CouponResult struct {
	Code    string `json:"code"`
	Applied bool   `json:"applied"`
	// Problem is one of the Coupon* codes when Applied is false.
	Problem string `json:"problem,omitempty"`
	Message string `json:"message,omitempty"`
	// For min_order: how much more food makes it apply.
	GapPaise int64 `json:"gap_paise,omitempty"`
}

// Offer is a public coupon as the cart shows it, worked out for this cart.
type Offer struct {
	Code             string     `json:"code"`
	Title            string     `json:"title"`
	Description      string     `json:"description"`
	Kind             string     `json:"kind"`
	Value            int64      `json:"value"`
	MaxDiscountPaise int64      `json:"max_discount_paise"`
	MinOrderPaise    int64      `json:"min_order_paise"`
	RestaurantOnly   bool       `json:"restaurant_only"`
	EndsAt           *time.Time `json:"ends_at,omitempty"`
	// Usable now; otherwise GapPaise says how much more food is needed.
	Usable       bool  `json:"usable"`
	GapPaise     int64 `json:"gap_paise,omitempty"`
	SavingsPaise int64 `json:"savings_paise"`
}

// couponUse is how often a coupon has been used: in all, by one customer, and
// by other accounts on the same phone.
type couponUse struct{ total, mine, phone int32 }

// buyer is how many orders a customer already has, in all and at the
// restaurant, the same for others on their phone, and their fraud state.
type buyer = ordersdb.BuyerFactsRow

// checkCoupon says why a coupon can't be used on this cart ("" = it can).
func checkCoupon(c ordersdb.OrdersCoupon, restaurantID uuid.UUID, itemsPaise int64, use couponUse, had buyer, now time.Time) (string, int64) {
	switch {
	case had.State != "":
		return CouponNotAllowed, 0
	case !c.IsActive || (c.StartsAt != nil && now.Before(*c.StartsAt)) || (c.EndsAt != nil && !now.Before(*c.EndsAt)):
		return CouponExpired, 0
	case c.RestaurantID.Valid && c.RestaurantID.UUID != restaurantID:
		return CouponNotHere, 0
	case c.FirstOrderOnly && had.Everywhere > 0:
		return CouponFirstOrder, 0
	case c.NewHereOnly && had.Here > 0:
		return CouponNewHere, 0
	case use.mine >= c.PerUserLimit:
		return CouponUsedUp, 0
	case c.FirstOrderOnly && had.PhoneEverywhere > 0, c.NewHereOnly && had.PhoneHere > 0, use.mine+use.phone >= c.PerUserLimit:
		return CouponUsedHere, 0
	case c.TotalLimit.Valid && use.total >= c.TotalLimit.Int32:
		return CouponSoldOut, 0
	case itemsPaise < c.MinOrderPaise:
		return CouponMinOrder, c.MinOrderPaise - itemsPaise
	}
	return "", 0
}

func couponMessage(problem string, gap int64) string {
	switch problem {
	case CouponDeliveryOnly:
		return "this coupon is for deliveries"
	case CouponMemberBetter:
		return "your membership already saves you more than this coupon"
	case CouponNotFound:
		return "we couldn't find this coupon"
	case CouponExpired:
		return "this coupon has ended"
	case CouponNotHere:
		return "this coupon is for another restaurant"
	case CouponFirstOrder:
		return "this coupon is for your first order"
	case CouponNewHere:
		return "this coupon is for your first order from this restaurant"
	case CouponUsedUp:
		return "you've already used this coupon"
	case CouponUsedHere:
		return "this coupon was already used from this phone"
	case CouponNotAllowed:
		return "coupons aren't available on your account; contact support"
	case CouponSoldOut:
		return "this coupon has run out"
	case CouponMinOrder:
		return fmt.Sprintf("add ₹%d more to use this coupon", (gap+99)/100)
	}
	return ""
}

func discountOf(c ordersdb.OrdersCoupon) *Discount {
	return &Discount{Code: c.Code, Kind: c.Kind, Value: c.Value, MaxPaise: c.MaxDiscountPaise, Restaurant: c.FundedBy == "restaurant"}
}

// NormalizeCode upper-cases and trims what the customer typed.
func NormalizeCode(s string) string { return strings.ToUpper(strings.TrimSpace(s)) }

// uses reads live use counts for several coupons in one query.
func uses(ctx context.Context, q *ordersdb.Queries, customerID uuid.UUID, phone string, ids []uuid.UUID) (map[uuid.UUID]couponUse, error) {
	out := map[uuid.UUID]couponUse{}
	if len(ids) == 0 {
		return out, nil
	}
	rows, err := q.CouponUses(ctx, ordersdb.CouponUsesParams{CustomerID: customerID, DeviceID: phone, CouponIds: ids})
	for _, r := range rows {
		out[r.CouponID] = couponUse{total: r.Total, mine: r.Mine, phone: r.Phone}
	}
	return out, err
}

// applyCoupon checks the typed code against the cart. It returns the
// discount to price with (nil when it doesn't apply) and the result to show.
func (s *Service) applyCoupon(ctx context.Context, customerID uuid.UUID, code string, restaurantID uuid.UUID, itemsPaise int64) (*Discount, *ordersdb.OrdersCoupon, *CouponResult, error) {
	res := &CouponResult{Code: code}
	c, err := s.q.GetCouponByCode(ctx, code)
	if errors.Is(err, pgx.ErrNoRows) {
		res.Problem, res.Message = CouponNotFound, couponMessage(CouponNotFound, 0)
		return nil, nil, res, nil
	}
	if err != nil {
		return nil, nil, nil, err
	}
	phone := s.phoneToCheck(ctx)
	u, err := uses(ctx, s.q, customerID, phone, []uuid.UUID{c.ID})
	if err != nil {
		return nil, nil, nil, err
	}
	live, err := s.q.BuyerFacts(ctx, ordersdb.BuyerFactsParams{CustomerID: customerID, RestaurantID: restaurantID, DeviceID: phone})
	if err != nil {
		return nil, nil, nil, err
	}
	if p, gap := checkCoupon(c, restaurantID, itemsPaise, u[c.ID], live, time.Now()); p != "" {
		res.Problem, res.Message, res.GapPaise = p, couponMessage(p, gap), gap
		return nil, &c, res, nil
	}
	res.Applied = true
	return discountOf(c), &c, res, nil
}

// offers lists the public coupons this customer could use here, best first:
// usable ones by savings, then the ones a little more food would unlock.
func (s *Service) offers(ctx context.Context, customerID, restaurantID uuid.UUID, p Pricing, lines []Line, distanceM int, tip int64, itemsPaise int64, pickup bool, member *Benefits) ([]Offer, error) {
	cs, err := s.q.ListOfferableCoupons(ctx, uuid.NullUUID{UUID: restaurantID, Valid: true})
	if err != nil || len(cs) == 0 {
		return []Offer{}, err
	}
	ids := make([]uuid.UUID, len(cs))
	for i, c := range cs {
		ids[i] = c.ID
	}
	phone := s.phoneToCheck(ctx)
	u, err := uses(ctx, s.q, customerID, phone, ids)
	if err != nil {
		return nil, err
	}
	live, err := s.q.BuyerFacts(ctx, ordersdb.BuyerFactsParams{CustomerID: customerID, RestaurantID: restaurantID, DeviceID: phone})
	if err != nil {
		return nil, err
	}
	// Savings are on top of what a membership gives anyway.
	without, err := p.Compute(lines, distanceM, tip, nil, member)
	if err != nil {
		return nil, err
	}
	now := time.Now()
	out := make([]Offer, 0, len(cs))
	for _, c := range cs {
		problem, gap := checkCoupon(c, restaurantID, itemsPaise, u[c.ID], live, now)
		if problem != "" && problem != CouponMinOrder {
			continue // nothing the customer can do about it in this cart
		}
		if pickup && c.Kind == "free_delivery" {
			continue
		}
		o := Offer{Code: c.Code, Title: c.Title, Description: c.Description, Kind: c.Kind, Value: c.Value,
			MaxDiscountPaise: c.MaxDiscountPaise, MinOrderPaise: c.MinOrderPaise, RestaurantOnly: c.RestaurantID.Valid,
			EndsAt: c.EndsAt, Usable: problem == "", GapPaise: gap}
		if o.Usable {
			if b, err := p.Compute(lines, distanceM, tip, discountOf(c), member); err == nil {
				if member != nil && b.CouponCode == "" {
					continue // the membership already saves as much
				}
				o.SavingsPaise = b.DiscountPaise - without.DiscountPaise
			}
		}
		out = append(out, o)
	}
	sort.SliceStable(out, func(i, j int) bool {
		a, b := out[i], out[j]
		if a.Usable != b.Usable {
			return a.Usable
		}
		if a.Usable {
			return a.SavingsPaise > b.SavingsPaise
		}
		return a.GapPaise < b.GapPaise
	})
	if len(out) > maxOffersInCart {
		out = out[:maxOffersInCart]
	}
	return out, nil
}

// redeem re-checks the coupon inside the order's transaction, with the coupon
// row locked so two orders can't both take the last use, and records the use.
func redeem(ctx context.Context, q *ordersdb.Queries, couponID, customerID uuid.UUID, phone string, restaurantID uuid.UUID, itemsPaise int64) error {
	c, err := q.LockCoupon(ctx, couponID)
	if err != nil {
		return err
	}
	u, err := uses(ctx, q, customerID, phone, []uuid.UUID{c.ID})
	if err != nil {
		return err
	}
	live, err := q.BuyerFacts(ctx, ordersdb.BuyerFactsParams{CustomerID: customerID, RestaurantID: restaurantID, DeviceID: phone})
	if err != nil {
		return err
	}
	if p, gap := checkCoupon(c, restaurantID, itemsPaise, u[c.ID], live, time.Now()); p != "" {
		return newErr(http.StatusConflict, "coupon_invalid", couponMessage(p, gap))
	}
	return nil
}

// ---------- the offers list for restaurant cards ----------

// OfferBadge is the short offer shown on a restaurant card.
type OfferBadge struct {
	Code             string `json:"code"`
	Title            string `json:"title"`
	Kind             string `json:"kind"`
	Value            int64  `json:"value"`
	MaxDiscountPaise int64  `json:"max_discount_paise"`
	MinOrderPaise    int64  `json:"min_order_paise"`
}

// OfferBadges is every live public offer: the ones good everywhere, and the
// best one per restaurant.
type OfferBadges struct {
	Everywhere   []OfferBadge          `json:"everywhere"`
	ByRestaurant map[string]OfferBadge `json:"by_restaurant"`
}

type badgeCache struct {
	mu    sync.Mutex
	at    time.Time
	value *OfferBadges
}

// Badges returns the live offers, cached a minute (they change rarely and
// every home screen asks).
func (s *Service) Badges(ctx context.Context) (*OfferBadges, error) {
	s.badges.mu.Lock()
	defer s.badges.mu.Unlock()
	if s.badges.value != nil && time.Since(s.badges.at) < offersCacheFor {
		return s.badges.value, nil
	}
	cs, err := s.q.ListLiveCoupons(ctx)
	if err != nil {
		return nil, err
	}
	out := &OfferBadges{Everywhere: []OfferBadge{}, ByRestaurant: map[string]OfferBadge{}}
	for _, c := range cs {
		b := OfferBadge{Code: c.Code, Title: c.Title, Kind: c.Kind, Value: c.Value, MaxDiscountPaise: c.MaxDiscountPaise, MinOrderPaise: c.MinOrderPaise}
		if !c.RestaurantID.Valid {
			out.Everywhere = append(out.Everywhere, b)
			continue
		}
		k := c.RestaurantID.UUID.String()
		if cur, ok := out.ByRestaurant[k]; !ok || badgeWorth(b) > badgeWorth(cur) {
			out.ByRestaurant[k] = b
		}
	}
	s.badges.value, s.badges.at = out, time.Now()
	return out, nil
}

// badgeWorth ranks offers for the card by what they'd save on a ₹400 order.
func badgeWorth(b OfferBadge) int64 {
	const typical = 40000
	var v int64
	switch b.Kind {
	case "percent":
		v = pct(typical, b.Value)
	case "flat":
		v = b.Value
	case "free_delivery":
		v = 2500
	}
	if b.MaxDiscountPaise > 0 {
		v = min(v, b.MaxDiscountPaise)
	}
	return v
}

func (s *Service) dropBadges() {
	s.badges.mu.Lock()
	s.badges.value = nil
	s.badges.mu.Unlock()
}

// ---------- admin ----------

// Coupon is a coupon as the admin sees it.
type Coupon struct {
	ID                 uuid.UUID  `json:"id"`
	Code               string     `json:"code"`
	Title              string     `json:"title"`
	Description        string     `json:"description"`
	Kind               string     `json:"kind"`
	Value              int64      `json:"value"`
	MaxDiscountPaise   int64      `json:"max_discount_paise"`
	MinOrderPaise      int64      `json:"min_order_paise"`
	FundedBy           string     `json:"funded_by"`
	RestaurantID       *uuid.UUID `json:"restaurant_id"`
	PerUserLimit       int32      `json:"per_user_limit"`
	TotalLimit         *int32     `json:"total_limit"`
	FirstOrderOnly     bool       `json:"first_order_only"`
	IsPublic           bool       `json:"is_public"`
	StartsAt           *time.Time `json:"starts_at"`
	EndsAt             *time.Time `json:"ends_at"`
	IsActive           bool       `json:"is_active"`
	Uses               int32      `json:"uses"`
	DiscountGivenPaise int64      `json:"discount_given_paise"`
	LiveNow            bool       `json:"live_now"`
	// SelfServe: made by the restaurant. Stopped: our team switched it off.
	SelfServe   bool `json:"self_serve"`
	Stopped     bool `json:"stopped"`
	NewHereOnly bool `json:"new_here_only"` // only people new to the restaurant
}

// CouponInput is what the admin form sends.
type CouponInput struct {
	Code             string     `json:"code"`
	Title            string     `json:"title"`
	Description      string     `json:"description"`
	Kind             string     `json:"kind"`
	Value            int64      `json:"value"`
	MaxDiscountPaise int64      `json:"max_discount_paise"`
	MinOrderPaise    int64      `json:"min_order_paise"`
	FundedBy         string     `json:"funded_by"`
	RestaurantID     *uuid.UUID `json:"restaurant_id"`
	PerUserLimit     int32      `json:"per_user_limit"`
	TotalLimit       *int32     `json:"total_limit"`
	FirstOrderOnly   bool       `json:"first_order_only"`
	IsPublic         bool       `json:"is_public"`
	StartsAt         *time.Time `json:"starts_at"`
	EndsAt           *time.Time `json:"ends_at"`
	IsActive         bool       `json:"is_active"`
}

// clean tidies the input and returns field errors (nil when fine).
func (in *CouponInput) clean() map[string]string {
	f := map[string]string{}
	in.Code = NormalizeCode(in.Code)
	in.Title = strings.TrimSpace(in.Title)
	in.Description = strings.TrimSpace(in.Description)
	if !couponCode.MatchString(in.Code) {
		f["code"] = "use 3 to 20 letters or digits, no spaces"
	}
	if n := utf8.RuneCountInString(in.Title); n < 3 || n > 60 {
		f["title"] = "use 3 to 60 characters"
	}
	if utf8.RuneCountInString(in.Description) > 200 {
		f["description"] = "use at most 200 characters"
	}
	switch in.Kind {
	case "percent":
		if in.Value < 100 || in.Value > 10000 {
			f["value"] = "between 1% and 100%"
		}
	case "flat":
		if in.Value < 100 || in.Value > maxCouponPaise {
			f["value"] = "between ₹1 and ₹500"
		}
		if in.MinOrderPaise < in.Value {
			f["min_order_paise"] = "should be at least the amount off"
		}
	case "free_delivery":
		in.Value, in.MaxDiscountPaise = 0, 0
		if in.FundedBy == "restaurant" {
			f["funded_by"] = "free delivery is paid for by the platform"
		}
	default:
		f["kind"] = "pick percent off, amount off or free delivery"
	}
	if in.MaxDiscountPaise < 0 || in.MaxDiscountPaise > maxCouponPaise {
		f["max_discount_paise"] = "between ₹0 (no cap) and ₹500"
	}
	if in.MinOrderPaise < 0 || in.MinOrderPaise > maxCouponMinOrder {
		f["min_order_paise"] = "between ₹0 and ₹5,000"
	}
	switch in.FundedBy {
	case "platform":
	case "restaurant":
		if in.RestaurantID == nil {
			f["restaurant_id"] = "pick the restaurant that pays for it"
		}
	default:
		f["funded_by"] = "pick who pays for the discount"
	}
	if in.PerUserLimit == 0 {
		in.PerUserLimit = 1
	}
	if in.PerUserLimit < 1 || in.PerUserLimit > 100 {
		f["per_user_limit"] = "between 1 and 100"
	}
	if in.TotalLimit != nil && (*in.TotalLimit < 1 || *in.TotalLimit > maxCouponUsesTotal) {
		f["total_limit"] = "between 1 and 10,00,000, or leave empty"
	}
	if in.StartsAt != nil && in.EndsAt != nil && !in.StartsAt.Before(*in.EndsAt) {
		f["ends_at"] = "must be after the start"
	}
	if len(f) == 0 {
		return nil
	}
	return f
}

func couponView(c ordersdb.OrdersCoupon, usesN int32, given int64, now time.Time) Coupon {
	v := Coupon{ID: c.ID, Code: c.Code, Title: c.Title, Description: c.Description, Kind: c.Kind, Value: c.Value,
		MaxDiscountPaise: c.MaxDiscountPaise, MinOrderPaise: c.MinOrderPaise, FundedBy: c.FundedBy,
		PerUserLimit: c.PerUserLimit, FirstOrderOnly: c.FirstOrderOnly, IsPublic: c.IsPublic,
		StartsAt: c.StartsAt, EndsAt: c.EndsAt, IsActive: c.IsActive, SelfServe: c.SelfServe, Stopped: c.Stopped, NewHereOnly: c.NewHereOnly, Uses: usesN, DiscountGivenPaise: given}
	if c.RestaurantID.Valid {
		id := c.RestaurantID.UUID
		v.RestaurantID = &id
	}
	if c.TotalLimit.Valid {
		n := c.TotalLimit.Int32
		v.TotalLimit = &n
	}
	p, _ := checkCoupon(c, c.RestaurantID.UUID, c.MinOrderPaise, couponUse{total: usesN}, buyer{}, now)
	v.LiveNow = p == ""
	return v
}

// ListCoupons is the admin list.
func (s *Service) ListCoupons(ctx context.Context) ([]Coupon, error) {
	rows, err := s.q.ListCoupons(ctx)
	if err != nil {
		return nil, err
	}
	now := time.Now()
	out := make([]Coupon, len(rows))
	for i, r := range rows {
		c := ordersdb.OrdersCoupon{ID: r.ID, Code: r.Code, Title: r.Title, Description: r.Description, Kind: r.Kind,
			Value: r.Value, MaxDiscountPaise: r.MaxDiscountPaise, MinOrderPaise: r.MinOrderPaise, FundedBy: r.FundedBy,
			RestaurantID: r.RestaurantID, PerUserLimit: r.PerUserLimit, TotalLimit: r.TotalLimit,
			FirstOrderOnly: r.FirstOrderOnly, IsPublic: r.IsPublic, StartsAt: r.StartsAt, EndsAt: r.EndsAt, IsActive: r.IsActive,
			SelfServe: r.SelfServe, Stopped: r.Stopped, NewHereOnly: r.NewHereOnly}
		out[i] = couponView(c, r.Uses, r.DiscountGivenPaise, now)
	}
	return out, nil
}

func fieldsErr(f map[string]string) error {
	return &Error{Status: http.StatusBadRequest, Code: "invalid_request", Message: "please check the highlighted fields", Fields: f}
}

func nullID(id *uuid.UUID) uuid.NullUUID {
	if id == nil {
		return uuid.NullUUID{}
	}
	return uuid.NullUUID{UUID: *id, Valid: true}
}

func nullInt(n *int32) pgtype.Int4 {
	if n == nil {
		return pgtype.Int4{}
	}
	return pgtype.Int4{Int32: *n, Valid: true}
}

// CreateCoupon adds a coupon.
func (s *Service) CreateCoupon(ctx context.Context, in CouponInput, by uuid.UUID) (Coupon, error) {
	if f := in.clean(); f != nil {
		return Coupon{}, fieldsErr(f)
	}
	c, err := s.q.CreateCoupon(ctx, ordersdb.CreateCouponParams{
		Code: in.Code, Title: in.Title, Description: in.Description, Kind: in.Kind, Value: in.Value,
		MaxDiscountPaise: in.MaxDiscountPaise, MinOrderPaise: in.MinOrderPaise, FundedBy: in.FundedBy,
		RestaurantID: nullID(in.RestaurantID), PerUserLimit: in.PerUserLimit, TotalLimit: nullInt(in.TotalLimit),
		FirstOrderOnly: in.FirstOrderOnly, IsPublic: in.IsPublic, StartsAt: in.StartsAt, EndsAt: in.EndsAt,
		IsActive: in.IsActive, CreatedBy: uuid.NullUUID{UUID: by, Valid: by != uuid.Nil},
	})
	if isUniqueViolation(err) {
		return Coupon{}, fieldsErr(map[string]string{"code": "another coupon already uses this code"})
	}
	if err != nil {
		return Coupon{}, err
	}
	s.dropBadges()
	return couponView(c, 0, 0, time.Now()), nil
}

// UpdateCoupon changes everything but the code.
func (s *Service) UpdateCoupon(ctx context.Context, id uuid.UUID, in CouponInput) (Coupon, error) {
	cur, err := s.q.LockCoupon(ctx, id) // outside a transaction: a plain read
	if errors.Is(err, pgx.ErrNoRows) {
		return Coupon{}, newErr(http.StatusNotFound, "not_found", "coupon not found")
	}
	if err != nil {
		return Coupon{}, err
	}
	in.Code = cur.Code
	if f := in.clean(); f != nil {
		return Coupon{}, fieldsErr(f)
	}
	c, err := s.q.UpdateCoupon(ctx, ordersdb.UpdateCouponParams{
		ID: id, Title: in.Title, Description: in.Description, Kind: in.Kind, Value: in.Value,
		MaxDiscountPaise: in.MaxDiscountPaise, MinOrderPaise: in.MinOrderPaise, FundedBy: in.FundedBy,
		RestaurantID: nullID(in.RestaurantID), PerUserLimit: in.PerUserLimit, TotalLimit: nullInt(in.TotalLimit),
		FirstOrderOnly: in.FirstOrderOnly, IsPublic: in.IsPublic, StartsAt: in.StartsAt, EndsAt: in.EndsAt, IsActive: in.IsActive,
	})
	if err != nil {
		return Coupon{}, err
	}
	s.dropBadges()
	all, err := s.ListCoupons(ctx)
	if err != nil {
		return Coupon{}, err
	}
	for _, v := range all {
		if v.ID == c.ID {
			return v, nil
		}
	}
	return couponView(c, 0, 0, time.Now()), nil
}

func isUniqueViolation(err error) bool {
	var pg *pgconn.PgError
	return errors.As(err, &pg) && pg.Code == "23505"
}
