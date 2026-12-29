package orders

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/kaushik199501/food-delivery-app/backend/internal/orders/ordersdb"
	"github.com/kaushik199501/food-delivery-app/backend/internal/payments"
	"github.com/kaushik199501/food-delivery-app/backend/internal/platform/auth"
	"github.com/kaushik199501/food-delivery-app/backend/internal/platform/settings"
)

// Topics for ratings and after-delivery tips (#28).
const (
	// TopicRated carries a restaurant's new rating; catalog keeps it for ranking.
	TopicRated = "order.rated"
	// TopicTip carries a paid after-delivery tip; the ledger pays the rider.
	TopicTip = "order.tip"
)

// RatingRules are the admin's settings for ratings and tips (orders settings row "ratings").
type RatingRules struct {
	// RateDays after delivery during which an order can be rated (and the rating changed).
	RateDays int `json:"rate_days"`
	// TipDays after delivery during which a tip can be added.
	TipDays int `json:"tip_days"`
	// TipMaxPaise is the largest tip after delivery.
	TipMaxPaise int64 `json:"tip_max_paise"`
	// HoldReviews sends every written review to a moderator first.
	HoldReviews bool `json:"hold_reviews"`
}

// DefaultRatingRules apply until an admin saves others.
func DefaultRatingRules() RatingRules {
	return RatingRules{RateDays: 7, TipDays: 2, TipMaxPaise: 50000}
}

// Validate keeps the rules sensible.
func (r RatingRules) Validate() error {
	switch {
	case r.RateDays < 1 || r.RateDays > 30:
		return fmt.Errorf("%w: orders can be rated for 1 to 30 days", settings.ErrInvalid)
	case r.TipDays < 0 || r.TipDays > 7:
		return fmt.Errorf("%w: tips can be added for 0 to 7 days", settings.ErrInvalid)
	case r.TipMaxPaise < 1000 || r.TipMaxPaise > 200000:
		return fmt.Errorf("%w: the largest tip must be ₹10 to ₹2,000", settings.ErrInvalid)
	}
	return nil
}

// RatingRules are the rules in force.
func (s *Service) RatingRules(ctx context.Context) RatingRules { return s.ratingRules.Get(ctx) }

// SetRatingRules saves new rules from an admin.
func (s *Service) SetRatingRules(ctx context.Context, r RatingRules, by uuid.UUID) (RatingRules, error) {
	if err := s.ratingRules.Put(ctx, r, by); err != nil {
		if errors.Is(err, settings.ErrInvalid) {
			return r, invalid(strings.TrimPrefix(err.Error(), settings.ErrInvalid.Error()+": "))
		}
		return r, err
	}
	return r, nil
}

// Quick tags customers tap instead of typing.
var (
	FoodTags     = []string{"tasty", "good_portion", "well_packed", "fresh", "hot", "cold", "small_portion", "too_spicy", "too_oily", "stale"}
	DeliveryTags = []string{"on_time", "polite", "careful", "late", "rude", "spilled"}
	// Tip amounts offered first.
	TipChoices = []int64{2000, 3000, 5000}
)

var (
	errNotDelivered  = newErr(http.StatusConflict, "not_delivered", "you can rate an order once it's delivered")
	errRateTooLate   = newErr(http.StatusConflict, "too_late", "it's too late to rate or tip for this order")
	errNoRiderToTip  = newErr(http.StatusConflict, "no_rider", "this order had no rider to tip")
	errAlreadyTipped = newErr(http.StatusConflict, "already_tipped", "you've already tipped for this order. Thank you!")
	errReplyFlagged  = newErr(http.StatusBadRequest, "reply_flagged", "replies can't have phone numbers, links or rude words")
	errNoReview      = newErr(http.StatusConflict, "no_review", "there's no review to answer or moderate")
)

const maxReview = 1000

// RatingInput is what the customer sends.
type RatingInput struct {
	FoodStars     int      `json:"food_stars"`
	DeliveryStars *int     `json:"delivery_stars,omitempty"`
	FoodTags      []string `json:"food_tags"`
	DeliveryTags  []string `json:"delivery_tags"`
	Review        string   `json:"review"`
}

// Rating is one order's rating as each side sees it.
type Rating struct {
	OrderID       uuid.UUID  `json:"order_id"`
	OrderCode     string     `json:"order_code"`
	RestaurantID  uuid.UUID  `json:"restaurant_id"`
	FoodStars     int        `json:"food_stars"`
	DeliveryStars *int       `json:"delivery_stars,omitempty"`
	FoodTags      []string   `json:"food_tags"`
	DeliveryTags  []string   `json:"delivery_tags"`
	Review        string     `json:"review"`
	ReviewStatus  string     `json:"review_status"`
	FlagReason    string     `json:"flag_reason,omitempty"` // staff only
	Reply         string     `json:"reply"`
	ReplyAt       *time.Time `json:"reply_at,omitempty"`
	CustomerID    *uuid.UUID `json:"customer_id,omitempty"` // admin only
	CreatedAt     time.Time  `json:"created_at"`
	UpdatedAt     time.Time  `json:"updated_at"`
}

func ratingView(r ordersdb.OrdersRating, actor string) Rating {
	v := Rating{
		OrderID: r.OrderID, OrderCode: r.OrderCode, RestaurantID: r.RestaurantID, FoodStars: int(r.FoodStars),
		FoodTags: r.FoodTags, DeliveryTags: r.DeliveryTags, Review: r.Review, ReviewStatus: r.ReviewStatus,
		Reply: r.Reply, ReplyAt: r.ReplyAt, CreatedAt: r.CreatedAt, UpdatedAt: r.UpdatedAt,
	}
	if r.DeliveryStars.Valid {
		n := int(r.DeliveryStars.Int16)
		v.DeliveryStars = &n
	}
	switch actor {
	case ActorAdmin:
		v.FlagReason = r.FlagReason
		v.CustomerID = &r.CustomerID
	case ActorRestaurant:
		// Delivery stars are about the rider, not the kitchen.
		v.DeliveryStars, v.DeliveryTags = nil, []string{}
		if r.ReviewStatus == "hidden" {
			v.Review = ""
		}
	}
	return v
}

// Tip is an after-delivery tip.
type Tip struct {
	AmountPaise int64      `json:"amount_paise"`
	Method      string     `json:"method"`
	Status      string     `json:"status"` // pending, paid
	PaidAt      *time.Time `json:"paid_at,omitempty"`
}

// RatingState tells the customer's rating screen what it can do.
type RatingState struct {
	CanRate     bool       `json:"can_rate"`
	RateUntil   *time.Time `json:"rate_until,omitempty"`
	HasRider    bool       `json:"has_rider"`
	Rating      *Rating    `json:"rating,omitempty"`
	CanTip      bool       `json:"can_tip"`
	Tip         *Tip       `json:"tip,omitempty"`
	TipChoices  []int64    `json:"tip_choices"`
	TipMaxPaise int64      `json:"tip_max_paise"`
	// What was tipped at checkout, so the screen can say thanks for it.
	CheckoutTipPaise int64    `json:"checkout_tip_paise"`
	FoodTags         []string `json:"food_tags"`
	DeliveryTags     []string `json:"delivery_tags"`
}

func windowOpen(o ordersdb.OrdersOrder, days int, now time.Time) (bool, *time.Time) {
	if o.Status != StatusDelivered || o.DeliveredAt == nil {
		return false, nil
	}
	until := o.DeliveredAt.Add(time.Duration(days) * 24 * time.Hour)
	return now.Before(until), &until
}

func (s *Service) customerOrder(ctx context.Context, customerID, orderID uuid.UUID) (ordersdb.OrdersOrder, error) {
	o, err := s.q.GetOrder(ctx, orderID)
	if errors.Is(err, pgx.ErrNoRows) || (err == nil && o.CustomerID != customerID) {
		return o, errNotFound
	}
	return o, err
}

// RatingFor is the customer's rating screen for one order.
func (s *Service) RatingFor(ctx context.Context, customerID, orderID uuid.UUID) (*RatingState, error) {
	o, err := s.customerOrder(ctx, customerID, orderID)
	if err != nil {
		return nil, err
	}
	rules := s.RatingRules(ctx)
	now := time.Now()
	st := &RatingState{HasRider: o.RiderID.Valid, TipChoices: TipChoices, TipMaxPaise: rules.TipMaxPaise,
		CheckoutTipPaise: o.TipPaise, FoodTags: FoodTags, DeliveryTags: DeliveryTags}
	st.CanRate, st.RateUntil = windowOpen(o, rules.RateDays, now)
	tipOpen, _ := windowOpen(o, rules.TipDays, now)
	if r, err := s.q.GetRating(ctx, orderID); err == nil {
		v := ratingView(r, ActorCustomer)
		st.Rating = &v
	} else if !errors.Is(err, pgx.ErrNoRows) {
		return nil, err
	}
	t, err := s.q.GetTip(ctx, orderID)
	switch {
	case err == nil:
		st.Tip = &Tip{AmountPaise: t.AmountPaise, Method: t.Method, Status: t.Status, PaidAt: t.PaidAt}
	case !errors.Is(err, pgx.ErrNoRows):
		return nil, err
	}
	st.CanTip = tipOpen && o.RiderID.Valid && (st.Tip == nil || st.Tip.Status != "paid")
	return st, nil
}

func cleanTags(in, allowed []string) ([]string, error) {
	out := []string{}
	for _, t := range in {
		if !slices.Contains(allowed, t) {
			return nil, invalid("unknown tag " + t)
		}
		if !slices.Contains(out, t) {
			out = append(out, t)
		}
	}
	return out, nil
}

// Rate saves (or, within the rating window, changes) the customer's rating
// and updates the restaurant's average for catalog.
func (s *Service) Rate(ctx context.Context, customerID, orderID uuid.UUID, in RatingInput) (*Rating, error) {
	o, err := s.customerOrder(ctx, customerID, orderID)
	if err != nil {
		return nil, err
	}
	if o.Status != StatusDelivered {
		return nil, errNotDelivered
	}
	rules := s.RatingRules(ctx)
	if open, _ := windowOpen(o, rules.RateDays, time.Now()); !open {
		return nil, errRateTooLate
	}
	if in.FoodStars < 1 || in.FoodStars > 5 {
		return nil, invalid("rate the food from 1 to 5 stars")
	}
	var delivery pgtype.Int2
	if in.DeliveryStars != nil && o.RiderID.Valid {
		if *in.DeliveryStars < 1 || *in.DeliveryStars > 5 {
			return nil, invalid("rate the delivery from 1 to 5 stars")
		}
		delivery = pgtype.Int2{Int16: int16(*in.DeliveryStars), Valid: true}
	}
	food, err := cleanTags(in.FoodTags, FoodTags)
	if err != nil {
		return nil, err
	}
	dtags, err := cleanTags(in.DeliveryTags, DeliveryTags)
	if err != nil {
		return nil, err
	}
	if !delivery.Valid {
		dtags = []string{}
	}
	in.Review = strings.TrimSpace(in.Review)
	if len([]rune(in.Review)) > maxReview {
		return nil, invalid(fmt.Sprintf("write up to %d characters", maxReview))
	}
	status, flag := "none", ""
	if in.Review != "" {
		status = "published"
		if flag = reviewProblem(in.Review); flag != "" {
			status = "pending"
		} else if rules.HoldReviews {
			status, flag = "pending", "all reviews are checked first"
		}
	}

	var out ordersdb.OrdersRating
	err = pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		q := s.q.WithTx(tx)
		if err := q.LockRestaurantRatings(ctx, o.RestaurantID.String()); err != nil {
			return err
		}
		// A moderator's "hide" stands until the text changes.
		if old, err := q.GetRating(ctx, orderID); err == nil && old.ReviewStatus == "hidden" && old.Review == in.Review {
			status, flag = "hidden", old.FlagReason
		}
		out, err = q.UpsertRating(ctx, ordersdb.UpsertRatingParams{
			OrderID: orderID, OrderCode: o.Code, CustomerID: customerID, RestaurantID: o.RestaurantID, RiderID: o.RiderID,
			FoodStars: int16(in.FoodStars), DeliveryStars: delivery, FoodTags: food, DeliveryTags: dtags,
			Review: in.Review, ReviewStatus: status, FlagReason: flag,
		})
		if err != nil {
			return err
		}
		return ratedOutbox(ctx, q, o.RestaurantID, orderID, o.RiderID, in.DeliveryStars)
	})
	if err != nil {
		return nil, err
	}
	v := ratingView(out, ActorCustomer)
	return &v, nil
}

// RatedEvent is a restaurant's rating after a change.
type RatedEvent struct {
	RestaurantID uuid.UUID `json:"restaurant_id"`
	Rating       float64   `json:"rating"`
	RatingCount  int       `json:"rating_count"`
	At           time.Time `json:"at"`
	// The delivery, for the rider's level (#51). No stars: food only.
	OrderID       uuid.UUID     `json:"order_id"`
	RiderID       uuid.NullUUID `json:"rider_id"`
	DeliveryStars *int          `json:"delivery_stars,omitempty"`
}

func ratedOutbox(ctx context.Context, q *ordersdb.Queries, restaurantID, orderID uuid.UUID, riderID uuid.NullUUID, stars *int) error {
	sum, err := q.RestaurantRatingSummary(ctx, restaurantID)
	if err != nil {
		return err
	}
	b, err := json.Marshal(RatedEvent{RestaurantID: restaurantID, Rating: sum.Rating, RatingCount: int(sum.RatingCount), At: time.Now().UTC(),
		OrderID: orderID, RiderID: riderID, DeliveryStars: stars})
	if err != nil {
		return err
	}
	return q.InsertOutbox(ctx, ordersdb.InsertOutboxParams{Topic: TopicRated, Key: restaurantID.String(), Payload: b})
}

// ---------- tips after delivery ----------

// TipInput is the customer adding a tip after delivery.
type TipInput struct {
	AmountPaise int64  `json:"amount_paise"`
	Method      string `json:"method"` // wallet or online
	ReturnURL   string `json:"return_url"`
}

// TipResult is the tip, plus the payment page for an online tip.
type TipResult struct {
	Tip Tip `json:"tip"`
	// CheckoutURL is the payment page for an online tip (a path is relative to orders).
	CheckoutURL string `json:"checkout_url,omitempty"`
}

// TipEvent is a paid after-delivery tip.
type TipEvent struct {
	OrderID     uuid.UUID `json:"order_id"`
	Code        string    `json:"code"`
	CustomerID  uuid.UUID `json:"customer_id"`
	RiderID     uuid.UUID `json:"rider_id"`
	AmountPaise int64     `json:"amount_paise"`
	Method      string    `json:"method"`
	At          time.Time `json:"at"`
}

// AddTip tips the rider after delivery, from the wallet at once or online
// through the payment page (paid when the gateway confirms).
func (s *Service) AddTip(ctx context.Context, customerID, orderID uuid.UUID, in TipInput) (*TipResult, error) {
	o, err := s.customerOrder(ctx, customerID, orderID)
	if err != nil {
		return nil, err
	}
	if o.Status != StatusDelivered {
		return nil, errNotDelivered
	}
	if !o.RiderID.Valid {
		return nil, errNoRiderToTip
	}
	rules := s.RatingRules(ctx)
	if open, _ := windowOpen(o, rules.TipDays, time.Now()); !open {
		return nil, errRateTooLate
	}
	if in.AmountPaise < 100 || in.AmountPaise > rules.TipMaxPaise || in.AmountPaise%100 != 0 {
		return nil, invalid(fmt.Sprintf("tip in whole rupees, up to ₹%d", rules.TipMaxPaise/100))
	}
	if in.Method != "wallet" && in.Method != "online" {
		return nil, invalid("method must be wallet or online")
	}
	if in.Method == "online" && s.pay == nil {
		return nil, errors.New("orders: payments are not set up")
	}

	var tip ordersdb.OrdersTip
	err = pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		q := s.q.WithTx(tx)
		t, err := q.UpsertPendingTip(ctx, ordersdb.UpsertPendingTipParams{
			OrderID: orderID, OrderCode: o.Code, CustomerID: customerID, RiderID: o.RiderID.UUID, AmountPaise: in.AmountPaise, Method: in.Method,
		})
		if errors.Is(err, pgx.ErrNoRows) {
			return errAlreadyTipped
		}
		if err != nil {
			return err
		}
		tip = t
		if in.Method != "wallet" {
			return nil
		}
		if err := s.pay.TipFromWallet(ctx, tx, customerID, orderID, in.AmountPaise, o.Code); err != nil {
			if errors.Is(err, payments.ErrWalletLow) {
				return errWalletLow
			}
			return err
		}
		tip, err = s.tipPaid(ctx, q, orderID, in.AmountPaise, "wallet")
		return err
	})
	if err != nil {
		return nil, err
	}
	res := &TipResult{Tip: Tip{AmountPaise: tip.AmountPaise, Method: tip.Method, Status: tip.Status, PaidAt: tip.PaidAt}}
	if tip.Status == "pending" {
		co, err := s.pay.Start(ctx, payments.ForTip, orderID, customerID, tip.AmountPaise, in.ReturnURL)
		if errors.Is(err, payments.ErrBadReturn) {
			return nil, invalid("return_url is not allowed")
		}
		if err != nil {
			return nil, err
		}
		res.CheckoutURL = co.URL
	}
	return res, nil
}

// TipPaid is the gateway confirming an online tip (payments.Orders).
func (s *Service) TipPaid(ctx context.Context, tx pgx.Tx, orderID uuid.UUID, amountPaise int64, method string) error {
	q := s.q.WithTx(tx)
	t, err := q.LockTip(ctx, orderID)
	if err != nil {
		return err
	}
	if t.Status == "paid" {
		return payments.ErrNotWaiting
	}
	if t.AmountPaise != amountPaise {
		// The customer changed the amount and paid an older attempt: give it back.
		return payments.ErrNotWaiting
	}
	_, err = s.tipPaid(ctx, q, orderID, amountPaise, method)
	return err
}

func (s *Service) tipPaid(ctx context.Context, q *ordersdb.Queries, orderID uuid.UUID, amount int64, method string) (ordersdb.OrdersTip, error) {
	t, err := q.MarkTipPaid(ctx, ordersdb.MarkTipPaidParams{OrderID: orderID, Method: method})
	if errors.Is(err, pgx.ErrNoRows) {
		return t, payments.ErrNotWaiting
	}
	if err != nil {
		return t, err
	}
	b, err := json.Marshal(TipEvent{OrderID: orderID, Code: t.OrderCode, CustomerID: t.CustomerID, RiderID: t.RiderID, AmountPaise: amount, Method: method, At: *t.PaidAt})
	if err != nil {
		return t, err
	}
	return t, q.InsertOutbox(ctx, ordersdb.InsertOutboxParams{Topic: TopicTip, Key: orderID.String(), Payload: b})
}

// TipCheck asks the gateway about an online tip when the customer comes back
// from the payment page before the webhook.
func (s *Service) TipCheck(ctx context.Context, customerID, orderID uuid.UUID) (*RatingState, error) {
	if _, err := s.customerOrder(ctx, customerID, orderID); err != nil {
		return nil, err
	}
	if s.pay != nil {
		if err := s.pay.Check(ctx, orderID); err != nil {
			s.log.Warn("orders: tip check", "order", orderID, "err", err)
		}
	}
	return s.RatingFor(ctx, customerID, orderID)
}

// ---------- restaurants, the public, riders ----------

// RatingSummary is a restaurant's average and how the stars spread.
type RatingSummary struct {
	Rating      float64 `json:"rating"`
	RatingCount int     `json:"rating_count"`
	Stars       [5]int  `json:"stars"` // count of 1★ … 5★
}

func summaryFrom(r ordersdb.RestaurantRatingSummaryRow) RatingSummary {
	return RatingSummary{Rating: r.Rating, RatingCount: int(r.RatingCount), Stars: [5]int{int(r.One), int(r.Two), int(r.Three), int(r.Four), int(r.Five)}}
}

// PublicReview is a review as anyone can read it: no names, no order codes.
type PublicReview struct {
	FoodStars int        `json:"food_stars"`
	FoodTags  []string   `json:"food_tags"`
	Review    string     `json:"review"`
	Reply     string     `json:"reply,omitempty"`
	ReplyAt   *time.Time `json:"reply_at,omitempty"`
	At        time.Time  `json:"at"`
}

// Reviews is a restaurant's public reviews page.
type Reviews struct {
	Summary RatingSummary  `json:"summary"`
	Reviews []PublicReview `json:"reviews"`
	HasMore bool           `json:"has_more"`
}

// PublicReviews lists a restaurant's published reviews, newest first.
func (s *Service) PublicReviews(ctx context.Context, restaurantID uuid.UUID, limit, offset int32) (*Reviews, error) {
	sum, err := s.q.RestaurantRatingSummary(ctx, restaurantID)
	if err != nil {
		return nil, err
	}
	rs, err := s.q.PublishedReviews(ctx, ordersdb.PublishedReviewsParams{RestaurantID: restaurantID, MaxRows: limit + 1, Skip: offset})
	if err != nil {
		return nil, err
	}
	out := &Reviews{Summary: summaryFrom(sum), Reviews: []PublicReview{}, HasMore: len(rs) > int(limit)}
	for i, r := range rs {
		if i == int(limit) {
			break
		}
		out.Reviews = append(out.Reviews, PublicReview{FoodStars: int(r.FoodStars), FoodTags: r.FoodTags, Review: r.Review, Reply: r.Reply, ReplyAt: r.ReplyAt, At: r.CreatedAt})
	}
	return out, nil
}

// RestaurantRatingsPage is the restaurant's own ratings tab.
type RestaurantRatingsPage struct {
	Summary RatingSummary `json:"summary"`
	Ratings []Rating      `json:"ratings"`
	HasMore bool          `json:"has_more"`
}

// RestaurantRatings lists every rating of a restaurant's orders (hidden
// reviews without their text), newest first.
func (s *Service) RestaurantRatings(ctx context.Context, c *auth.Claims, restaurantID uuid.UUID, limit, offset int32) (*RestaurantRatingsPage, error) {
	if !c.Manages(restaurantID) {
		return nil, errForbidden
	}
	sum, err := s.q.RestaurantRatingSummary(ctx, restaurantID)
	if err != nil {
		return nil, err
	}
	rs, err := s.q.RestaurantRatings(ctx, ordersdb.RestaurantRatingsParams{RestaurantID: restaurantID, MaxRows: limit + 1, Skip: offset})
	if err != nil {
		return nil, err
	}
	out := &RestaurantRatingsPage{Summary: summaryFrom(sum), Ratings: []Rating{}, HasMore: len(rs) > int(limit)}
	for i, r := range rs {
		if i == int(limit) {
			break
		}
		out.Ratings = append(out.Ratings, ratingView(r, ActorRestaurant))
	}
	return out, nil
}

// Reply is the restaurant answering a review in public. Writing again replaces it.
func (s *Service) Reply(ctx context.Context, c *auth.Claims, orderID uuid.UUID, text string) (*Rating, error) {
	r, err := s.q.GetRating(ctx, orderID)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, errNotFound
	}
	if err != nil {
		return nil, err
	}
	if !c.Manages(r.RestaurantID) {
		return nil, errForbidden
	}
	text = strings.TrimSpace(text)
	if text == "" || len([]rune(text)) > 500 {
		return nil, invalid("write a reply of up to 500 characters")
	}
	if reviewProblem(text) != "" {
		return nil, errReplyFlagged
	}
	r, err = s.q.SetRatingReply(ctx, ordersdb.SetRatingReplyParams{OrderID: orderID, Reply: text})
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, errNoReview
	}
	if err != nil {
		return nil, err
	}
	v := ratingView(r, ActorRestaurant)
	return &v, nil
}

// RiderRating is a rider's own average and recent tips.
type RiderRating struct {
	Rating        float64 `json:"rating"`
	RatingCount   int     `json:"rating_count"`
	TipsPaise30d  int64   `json:"tips_paise_30d"`
	TipsCount30d  int     `json:"tips_count_30d"`
	ShowRatingMin int     `json:"show_rating_min"`
}

// RiderRatingFor is the rider's rating over their last 100 rated trips and
// after-delivery tips in the last 30 days.
func (s *Service) RiderRatingFor(ctx context.Context, riderID uuid.UUID) (*RiderRating, error) {
	r, err := s.q.RiderRatingSummary(ctx, uuid.NullUUID{UUID: riderID, Valid: true})
	if err != nil {
		return nil, err
	}
	t, err := s.q.RiderTipsSince(ctx, ordersdb.RiderTipsSinceParams{RiderID: riderID, Since: ptr(time.Now().Add(-30 * 24 * time.Hour))})
	if err != nil {
		return nil, err
	}
	return &RiderRating{Rating: math.Round(r.Rating*10) / 10, RatingCount: int(r.RatingCount), TipsPaise30d: t.Paise, TipsCount30d: int(t.Tips), ShowRatingMin: 5}, nil
}

// ---------- moderation ----------

// AdminReviews lists reviews waiting for a moderator (pending) or hidden ones.
func (s *Service) AdminReviews(ctx context.Context, view string, limit, offset int32) ([]Rating, error) {
	var rs []ordersdb.OrdersRating
	var err error
	if view == "hidden" {
		rs, err = s.q.HiddenReviews(ctx, ordersdb.HiddenReviewsParams{MaxRows: limit, Skip: offset})
	} else {
		rs, err = s.q.PendingReviews(ctx, ordersdb.PendingReviewsParams{MaxRows: limit, Skip: offset})
	}
	if err != nil {
		return nil, err
	}
	out := make([]Rating, len(rs))
	for i, r := range rs {
		out[i] = ratingView(r, ActorAdmin)
	}
	return out, nil
}

// Moderate publishes or hides a review. The stars always count.
func (s *Service) Moderate(ctx context.Context, by, orderID uuid.UUID, publish bool) (*Rating, error) {
	to := "hidden"
	if publish {
		to = "published"
	}
	r, err := s.q.ModerateReview(ctx, ordersdb.ModerateReviewParams{OrderID: orderID, ReviewStatus: to, ModeratedBy: uuid.NullUUID{UUID: by, Valid: true}})
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, errNoReview
	}
	if err != nil {
		return nil, err
	}
	v := ratingView(r, ActorAdmin)
	return &v, nil
}
