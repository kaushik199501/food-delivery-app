// Package orders takes orders from customers and moves them through
// restaurant acceptance, pickup and delivery.
package orders

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"math/big"
	"net/http"
	"sort"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/kaushik199501/food-delivery-app/backend/internal/orders/ordersdb"
	"github.com/kaushik199501/food-delivery-app/backend/internal/payments"
	"github.com/kaushik199501/food-delivery-app/backend/internal/platform/auth"
	"github.com/kaushik199501/food-delivery-app/backend/internal/platform/blob"
	"github.com/kaushik199501/food-delivery-app/backend/internal/platform/geo"
	"github.com/kaushik199501/food-delivery-app/backend/internal/platform/httpx"
	"github.com/kaushik199501/food-delivery-app/backend/internal/platform/people"
	"github.com/kaushik199501/food-delivery-app/backend/internal/platform/settings"
)

// Kafka topics this service publishes.
const (
	TopicOrderPlaced        = "order.placed"
	TopicOrderStatusChanged = "order.status_changed"
)

// Error is a failure the client can act on.
type Error struct {
	Status  int
	Code    string
	Message string
	Fields  map[string]string // field -> message, for forms
	is      error             // the general case this is one of, for errors.Is
}

func (e *Error) Unwrap() error { return e.is }

func (e *Error) Error() string { return e.Code + ": " + e.Message }

func newErr(status int, code, msg string) *Error {
	return &Error{Status: status, Code: code, Message: msg}
}

func invalid(msg string) *Error { return newErr(http.StatusBadRequest, "invalid_request", msg) }

var (
	errNotFound        = newErr(http.StatusNotFound, "not_found", "order not found")
	errNotAllowed      = newErr(http.StatusConflict, "invalid_transition", "the order can't be changed that way now")
	errForbidden       = newErr(http.StatusForbidden, "forbidden", "you can't act on this order")
	errRestaurantGone  = newErr(http.StatusNotFound, "restaurant_not_found", "this restaurant is no longer available")
	errRestaurantShut  = newErr(http.StatusConflict, "restaurant_closed", "the restaurant isn't taking orders right now")
	errItemUnavailable = newErr(http.StatusConflict, "item_unavailable", "some items are no longer available")
	errTooFar          = newErr(http.StatusUnprocessableEntity, "not_serviceable", "this restaurant doesn't deliver to that address")
	errNoZone          = newErr(http.StatusUnprocessableEntity, "not_serviceable", "we don't deliver to this address yet")
	errWrongOTP        = newErr(http.StatusUnprocessableEntity, "wrong_otp", "that code doesn't match")
	errNoRider         = newErr(http.StatusConflict, "no_rider", "no delivery partner is assigned yet")
	errWalletLow       = newErr(http.StatusConflict, "wallet_low", "your wallet balance is less than the total; pick another way to pay")
	errNotAwaiting     = newErr(http.StatusConflict, "not_awaiting_payment", "this order isn't waiting for a payment")
)

// Service implements order placement and the order lifecycle.
type Service struct {
	pool    *pgxpool.Pool
	q       *ordersdb.Queries
	catalog Catalog
	pricing *settings.Store[Pricing]
	guards  *settings.Store[Safeguards]
	support *settings.Store[SupportRules]
	// ratingRules are the admin's settings for ratings and tips (#28).
	ratingRules *settings.Store[RatingRules]
	opsRules    *settings.Store[OpsRules]
	referral    *settings.Store[ReferralRules]
	party       *settings.Store[PartyRules]
	ownOffers   *settings.Store[OfferLimits]
	giftSecret  []byte
	blobs       blob.Store // private files: complaint photos
	badges      badgeCache
	plans       planCache
	benchmarks  benchmarkCache // comparisons with nearby outlets (#47)
	cohorts     cohortCache    // returning customers (#54)
	// Tills (#48).
	pos          PosCatalog
	posLocal     bool
	posLimit     posLimiter
	posCodeCache posCodeCache
	pay          *payments.Service
	risk         *settings.Store[RiskRules]
	people       people.Directory
	// webURL is the customer website, for tracking links (#37).
	webURL string
	log    *slog.Logger
}

// NewService builds the service. pricing is the built-in default; an admin's
// saved pricing (orders.settings) overrides it, re-read every 30 s.
// pay takes online payments, refunds and the wallet; it is given this
// service back so a captured payment can place its order.
func NewService(pool *pgxpool.Pool, catalog Catalog, pricing Pricing, pay *payments.Service, log *slog.Logger) *Service {
	q := ordersdb.New(pool)
	backend := settings.Backend{
		Get: q.GetSetting,
		Put: func(ctx context.Context, key string, value []byte, by uuid.NullUUID) error {
			return q.PutSetting(ctx, ordersdb.PutSettingParams{Key: key, Value: value, UpdatedBy: by})
		},
	}
	store := settings.New("pricing", backend, func() Pricing { return pricing }, 30*time.Second, log)
	guards := settings.New("safeguards", backend, DefaultSafeguards, 30*time.Second, log)
	support := settings.New("support", backend, DefaultSupportRules, 30*time.Second, log)
	ratingRules := settings.New("ratings", backend, DefaultRatingRules, 30*time.Second, log)
	opsRules := settings.New("restaurant_ops", backend, DefaultOpsRules, 30*time.Second, log)
	svc := &Service{pool: pool, q: q, catalog: catalog, pricing: store, guards: guards, support: support, ratingRules: ratingRules, opsRules: opsRules, pay: pay,
		risk:      settings.New("risk", backend, DefaultRiskRules, 30*time.Second, log),
		referral:  settings.New("referral", backend, DefaultReferralRules, 30*time.Second, log),
		party:     settings.New("party", backend, DefaultPartyRules, 30*time.Second, log),
		ownOffers: settings.New("restaurant_offers", backend, DefaultOfferLimits, 30*time.Second, log), log: log}
	pay.SetOrders(svc)
	return svc
}

// CartLine is one line the app sends. Prices come from the catalog, never the app.
type CartLine struct {
	ItemID   uuid.UUID `json:"item_id"`
	Quantity int       `json:"quantity"`
	// The size picked, for dishes with sizes.
	VariantID *uuid.UUID `json:"variant_id,omitempty"`
	// Add-ons picked.
	AddonIDs []uuid.UUID `json:"addon_ids,omitempty"`
	// Whose line it is in a group order; set by the server only.
	memberID uuid.UUID
	forName  string
}

// key identifies a dish with its choices: the same dish with different
// add-ons is a separate line.
func (l CartLine) key() string {
	ids := make([]string, len(l.AddonIDs))
	for i, a := range l.AddonIDs {
		ids[i] = a.String()
	}
	sort.Strings(ids)
	v := ""
	if l.VariantID != nil {
		v = l.VariantID.String()
	}
	return l.ItemID.String() + "|" + v + "|" + strings.Join(ids, ",") + "|" + l.memberID.String()
}

// Address is where the order goes.
type Address struct {
	Text string  `json:"text"`
	Lat  float64 `json:"lat"`
	Lng  float64 `json:"lng"`
}

// Cart is what the customer wants to order.
type Cart struct {
	RestaurantID uuid.UUID  `json:"restaurant_id"`
	Lines        []CartLine `json:"lines"`
	Address      Address    `json:"address"`
	TipPaise     int64      `json:"tip_paise"`
	// CouponCode is what the customer typed or picked; "" = none.
	CouponCode string `json:"coupon_code,omitempty"`
	// Fulfilment is Delivery ("" means that) or Pickup; pickup needs no address.
	Fulfilment string `json:"fulfilment,omitempty"`
	// ScheduledFor is the start of the slot picked (#35); nil = as soon as possible.
	ScheduledFor *time.Time `json:"scheduled_for,omitempty"`
	// GroupCode orders a group's shared cart (#38): the lines are everyone's
	// and `lines` and `restaurant_id` are ignored. Host only.
	GroupCode string `json:"group_code,omitempty"`
	group     *ordersdb.OrdersGroup
}

// QuoteLine is a priced line, echoed back for the bill.
type QuoteLine struct {
	ItemID         uuid.UUID `json:"item_id"`
	Name           string    `json:"name"`
	UnitPricePaise int64     `json:"unit_price_paise"`
	Quantity       int       `json:"quantity"`
	IsVeg          bool      `json:"is_veg"`
	// Options is the size and add-ons as text, e.g. "Full · Raita".
	Options   string      `json:"options"`
	VariantID *uuid.UUID  `json:"variant_id,omitempty"`
	AddonIDs  []uuid.UUID `json:"addon_ids"`
	// LineNo identifies a placed order's line (complaints name lines by it).
	LineNo int32 `json:"line_no,omitempty"`
	// ForName is whose dish it is in a group order.
	ForName  string `json:"for_name,omitempty"`
	memberID uuid.UUID
}

// Quote is the bill for a cart before it is placed.
type Quote struct {
	RestaurantName string      `json:"restaurant_name"`
	Lines          []QuoteLine `json:"lines"`
	Bill           Bill        `json:"bill"`
	EtaMinutes     int         `json:"eta_minutes"`
	// Delays explain a longer ETA (absent when there are none).
	Delays *Delays `json:"delays,omitempty"`
	// Coupon says whether the coupon in the cart applies (absent when none).
	Coupon *CouponResult `json:"coupon,omitempty"`
	// Offers are public coupons for this cart, best first.
	Offers []Offer `json:"offers"`
	// WalletBalancePaise lets the cart offer "pay from wallet" when it covers the total.
	WalletBalancePaise int64 `json:"wallet_balance_paise"`
	// PickupAvailable: this restaurant lets customers collect.
	PickupAvailable bool `json:"pickup_available"`
	// Split is each person's part of a group order's bill.
	Split []Share `json:"split,omitempty"`
	// Member is the customer's membership, when it is running.
	Member *QuoteMember `json:"member,omitempty"`
	// MemberOffer is what joining would save on this cart, for customers who aren't members.
	MemberOffer   *MemberOffer `json:"member_offer,omitempty"`
	member        *ordersdb.OrdersMembership
	restaurant    CatalogRestaurant
	coupon        *ordersdb.OrdersCoupon
	travelMinutes int
	zone          uuid.NullUUID // where it is delivered
}

// Delays are why an ETA is longer than usual, so the app can say so.
type Delays struct {
	// The kitchen is busy: food takes this much longer.
	BusyMinutes int `json:"busy_minutes"`
	// Rain, demand, traffic or festival in the delivery area.
	ZoneMinutes int    `json:"zone_minutes"`
	ZoneReason  string `json:"zone_reason,omitempty"`
}

func (s *Service) validateCart(c Cart, p Pricing) error {
	if len(c.Lines) == 0 {
		return invalid("the cart is empty")
	}
	most := p.MaxItemsPerOrder
	if c.group != nil {
		most = maxGroupLines
	}
	if len(c.Lines) > most {
		return invalid("too many different items")
	}
	seen := map[string]bool{}
	for _, l := range c.Lines {
		if l.Quantity < 1 || l.Quantity > p.MaxQuantityPerItem {
			return invalid(fmt.Sprintf("quantity must be between 1 and %d", p.MaxQuantityPerItem))
		}
		if len(l.AddonIDs) > 30 {
			return invalid("too many add-ons on one dish")
		}
		if seen[l.key()] {
			return invalid("each dish with the same choices may appear once; use quantity")
		}
		seen[l.key()] = true
	}
	if c.TipPaise < 0 || c.TipPaise > p.MaxTipPaise {
		return invalid("tip is out of range")
	}
	if len(c.CouponCode) > 40 {
		return invalid("coupon code is too long")
	}
	if err := c.validateKind(); err != nil {
		return err
	}
	if c.Fulfilment == Pickup {
		return nil // the address is the restaurant's
	}
	if c.Address.Lat < -90 || c.Address.Lat > 90 || c.Address.Lng < -180 || c.Address.Lng > 180 || (c.Address.Lat == 0 && c.Address.Lng == 0) {
		return invalid("address location is missing")
	}
	// Saved addresses join flat, area and landmark: up to about 420 characters.
	if strings.TrimSpace(c.Address.Text) == "" || utf8.RuneCountInString(c.Address.Text) > 450 {
		return invalid("address text is required (up to 450 characters)")
	}
	return nil
}

// Quote prices a cart with live catalog prices, for the customer's own cart
// screen: it also checks their coupon and lists offers they could use.
func (s *Service) Quote(ctx context.Context, customerID uuid.UUID, c Cart) (*Quote, error) {
	return s.quote(ctx, customerID, c, true)
}

func (s *Service) quote(ctx context.Context, customerID uuid.UUID, c Cart, withOffers bool) (*Quote, error) {
	pricing := s.pricing.Get(ctx)
	if err := s.fillFromGroup(ctx, customerID, &c); err != nil {
		return nil, err
	}
	if err := s.validateCart(c, pricing); err != nil {
		return nil, err
	}
	pickup := c.Fulfilment == Pickup
	pc, err := s.catalog.PriceCheck(ctx, c.RestaurantID, c.Lines,
		Destination{Point: geo.Point{Lat: c.Address.Lat, Lng: c.Address.Lng}, Pickup: pickup, At: c.ScheduledFor})
	if errors.Is(err, ErrRestaurantNotFound) {
		return nil, errRestaurantGone
	}
	if err != nil {
		return nil, err
	}
	if !pc.Restaurant.IsAcceptingOrders {
		return nil, errRestaurantShut
	}
	if pickup && !pc.Restaurant.OffersPickup {
		return nil, errNoPickup
	}
	if err := serviceable(pc.Serviceability); err != nil {
		if c.ScheduledFor != nil && errors.Is(err, errClosedNow) {
			return nil, errSlotGone
		}
		return nil, err
	}
	var inZone uuid.NullUUID
	switch {
	case pickup:
		pricing = pricing.forPickup()
	case c.ScheduledFor != nil && time.Until(*c.ScheduledFor) > surgeHolds:
		pricing.SurgeOn = false // today's rush isn't tomorrow's
	}
	if pc.Serviceability != nil && !pickup {
		if id := pc.Serviceability.Zone.ID; id != nil {
			inZone = uuid.NullUUID{UUID: *id, Valid: true}
		}
		pricing = withZoneFee(pricing, pc.Serviceability.Zone.ExtraFeePaise, pc.Serviceability.Zone.DelayReason)
	}
	if len(pc.Lines) != len(c.Lines) {
		return nil, fmt.Errorf("catalog priced %d of %d lines", len(pc.Lines), len(c.Lines))
	}
	q := &Quote{RestaurantName: pc.Restaurant.Name, restaurant: pc.Restaurant, PickupAvailable: pc.Restaurant.OffersPickup, zone: inZone}
	lines := make([]Line, 0, len(c.Lines))
	for i, l := range c.Lines {
		it := pc.Lines[i]
		switch {
		case it.ItemID != l.ItemID:
			return nil, fmt.Errorf("catalog priced line %d out of order", i)
		case it.Problem == "options":
			return nil, newErr(http.StatusConflict, "options_changed", fmt.Sprintf("the choices for %s have changed; please pick them again", it.Name))
		case it.Problem != "" || it.UnitPricePaise <= 0:
			return nil, errItemUnavailable
		}
		addons := it.AddonIDs
		if addons == nil {
			addons = []uuid.UUID{}
		}
		q.Lines = append(q.Lines, QuoteLine{ItemID: it.ItemID, Name: it.Name, UnitPricePaise: it.UnitPricePaise, Quantity: l.Quantity,
			IsVeg: it.IsVeg, Options: it.Options, VariantID: it.VariantID, AddonIDs: addons, ForName: l.forName, memberID: l.memberID})
		lines = append(lines, Line{UnitPricePaise: it.UnitPricePaise, Quantity: l.Quantity})
	}
	dist := 0
	if !pickup {
		dist = DistanceM(pc.Restaurant.Lat, pc.Restaurant.Lng, c.Address.Lat, c.Address.Lng)
	}
	if dist > pricing.MaxDistanceM {
		return nil, errTooFar
	}
	var items int64
	for _, l := range lines {
		items += l.UnitPricePaise * int64(l.Quantity)
	}
	var discount *Discount
	if code := NormalizeCode(c.CouponCode); code != "" {
		d, coupon, res, err := s.applyCoupon(ctx, customerID, code, c.RestaurantID, items)
		if err != nil {
			return nil, err
		}
		if d != nil && pickup && d.Kind == "free_delivery" {
			d, res = nil, &CouponResult{Code: code, Problem: CouponDeliveryOnly, Message: couponMessage(CouponDeliveryOnly, 0)}
		}
		discount, q.Coupon = d, res
		if d != nil {
			q.coupon = coupon
		}
	}
	benefits, err := s.quoteMember(ctx, customerID, q, items, pickup)
	if err != nil {
		return nil, err
	}
	bill, err := pricing.Compute(lines, dist, c.TipPaise, discount, benefits)
	if err != nil {
		return nil, err
	}
	if discount != nil && bill.CouponCode == "" {
		q.Coupon = &CouponResult{Code: discount.Code, Problem: CouponMemberBetter, Message: couponMessage(CouponMemberBetter, 0)}
		q.coupon = nil
	}
	q.Bill = bill
	q.Split = splitBill(q.Lines, bill.TotalPaise)
	q.Offers = []Offer{}
	if withOffers {
		if q.Offers, err = s.offers(ctx, customerID, c.RestaurantID, pricing, lines, dist, c.TipPaise, items, pickup, benefits); err != nil {
			return nil, err
		}
		if benefits == nil {
			if q.MemberOffer, err = s.memberOffer(ctx, pricing, lines, dist, c.TipPaise, discount, bill); err != nil {
				return nil, err
			}
		}
		if q.WalletBalancePaise, err = s.pay.Balance(ctx, customerID); err != nil {
			return nil, err
		}
	}
	busy, zone, reason := int(pc.Restaurant.BusyMinutes), 0, ""
	if pc.Serviceability != nil {
		zone, reason = pc.Serviceability.Zone.DelayMinutes, pc.Serviceability.Zone.DelayReason
	}
	prep := int(pc.Restaurant.PrepTimeMinutes) + busy
	if pickup {
		q.EtaMinutes, zone = prep, 0
	} else {
		q.EtaMinutes = geo.ETAMinutes(prep, dist) + zone
	}
	q.travelMinutes = q.EtaMinutes - prep
	if busy > 0 || zone > 0 {
		q.Delays = &Delays{BusyMinutes: busy, ZoneMinutes: zone, ZoneReason: reason}
	}
	if c.ScheduledFor != nil && time.Until(*c.ScheduledFor) < time.Duration(q.EtaMinutes)*time.Minute {
		return nil, errSlotGone
	}
	return q, nil
}

// serviceable turns the catalog's answer into the message the customer sees.
func serviceable(sv *Serviceability) error {
	if sv == nil {
		return nil // an older catalog: hours and zones not checked
	}
	switch {
	case sv.Zone.Status == "outside":
		return errNoZone
	case sv.Zone.Status == "paused":
		msg := "we've paused deliveries in this area for a while"
		if sv.Zone.Reason != "" {
			msg += ": " + sv.Zone.Reason
		}
		return newErr(http.StatusConflict, "zone_paused", msg)
	case !sv.SameZone:
		return errTooFar
	case !sv.OpenNow:
		msg := "the restaurant is closed now"
		if sv.OpensAt != nil {
			msg += "; it opens at " + sv.OpensAt.In(kolkata).Format("3:04 PM Mon")
		}
		return &Error{Status: http.StatusConflict, Code: errClosedNow.Code, Message: msg, is: errClosedNow}
	}
	return nil
}

var kolkata = time.FixedZone("IST", 5*3600+1800)

// PlaceRequest is a cart plus payment choice.
type PlaceRequest struct {
	Cart
	PaymentMethod  string `json:"payment_method"`
	DeliveryNote   string `json:"delivery_note"`
	IdempotencyKey string `json:"idempotency_key"`
	// Receiver is set when the order is for someone else (#37).
	Receiver *Receiver `json:"receiver,omitempty"`
}

// Place creates the order. Repeating a request with the same idempotency key
// returns the first order instead of creating another (safe to retry on bad networks).
func (s *Service) Place(ctx context.Context, customerID uuid.UUID, r PlaceRequest) (*OrderView, error) {
	if r.PaymentMethod != "cod" && r.PaymentMethod != "online" && r.PaymentMethod != "wallet" {
		return nil, invalid("payment_method must be cod, online or wallet")
	}
	if k := r.IdempotencyKey; len(k) < 8 || len(k) > 64 {
		return nil, invalid("idempotency_key must be 8 to 64 characters")
	}
	if len(r.DeliveryNote) > 200 {
		return nil, invalid("delivery note is too long")
	}
	if r.Fulfilment == "" {
		r.Fulfilment = Delivery
	}
	if r.Fulfilment == Pickup && r.PaymentMethod == "cod" {
		return nil, errPrepayPickup
	}
	to, err := r.receiver()
	if err != nil {
		return nil, err
	}
	if id, err := s.q.GetOrderIDByIdempotencyKey(ctx, ordersdb.GetOrderIDByIdempotencyKeyParams{CustomerID: customerID, IdempotencyKey: r.IdempotencyKey}); err == nil {
		return s.view(ctx, id, ActorCustomer)
	}
	// A blocked account's token can work for a few minutes more.
	if state, err := s.q.RiskState(ctx, customerID); err != nil {
		return nil, err
	} else if state == RiskBlocked {
		return nil, errBlocked
	}
	if err := s.fillFromGroup(ctx, customerID, &r.Cart); err != nil {
		return nil, err
	}
	if r.group != nil && r.group.Status != GroupLocked {
		return nil, errGroupNotLocked
	}
	q, err := s.quote(ctx, customerID, r.Cart, false)
	if err != nil {
		return nil, err
	}
	if q.Coupon != nil && !q.Coupon.Applied {
		// The cart showed the coupon as applied a moment ago; say why it no longer is.
		return nil, newErr(http.StatusConflict, "coupon_invalid", q.Coupon.Message)
	}
	code, err := randomString(codeAlphabet, 6)
	if err != nil {
		return nil, err
	}
	dOTP, _ := randomString("0123456789", 4)
	pOTP, _ := randomString("0123456789", 4)
	track := pgtype.Text{}
	if r.Receiver != nil {
		if track.String, err = randomString(tokenAlphabet, 24); err != nil {
			return nil, err
		}
		track.Valid = true
	}
	if r.Fulfilment == Pickup {
		r.Address = Address{Text: "Pickup at the counter", Lat: q.restaurant.Lat, Lng: q.restaurant.Lng}
	}
	release := releaseAt(r.ScheduledFor, q.EtaMinutes)

	var orderID uuid.UUID
	err = pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		qtx := s.q.WithTx(tx)
		if d := deviceOf(ctx); d != "" {
			if err := qtx.SawDevice(ctx, ordersdb.SawDeviceParams{DeviceID: d, CustomerID: customerID}); err != nil {
				return err
			}
		}
		if q.coupon != nil {
			// Before the insert, so a first-order coupon doesn't count this order.
			if err := redeem(ctx, qtx, q.coupon.ID, customerID, s.phoneToCheck(ctx), r.RestaurantID, q.Bill.ItemsTotalPaise); err != nil {
				return err
			}
		}
		membership := uuid.NullUUID{}
		if q.member != nil && q.Bill.MemberSavingPaise > 0 {
			membership = uuid.NullUUID{UUID: q.member.ID, Valid: true}
			if _, err := qtx.MembershipStillLive(ctx, q.member.ID); errors.Is(err, pgx.ErrNoRows) {
				return errMembershipOver
			} else if err != nil {
				return err
			}
		}
		status, expires := firstStatus(release), (*time.Time)(nil)
		if r.PaymentMethod == "online" {
			// Waits for the payment; the restaurant sees it once paid.
			t := time.Now().Add(PaymentWindow)
			status, expires = StatusAwaitingPayment, &t
		}
		id, err := qtx.InsertOrder(ctx, ordersdb.InsertOrderParams{
			Status: status, PaymentExpiresAt: expires,
			Code: code[:3] + "-" + code[3:], CustomerID: customerID,
			RestaurantID: r.RestaurantID, RestaurantName: q.RestaurantName,
			RestaurantLat: q.restaurant.Lat, RestaurantLng: q.restaurant.Lng,
			ItemsTotalPaise: q.Bill.ItemsTotalPaise, DeliveryFeePaise: q.Bill.DeliveryFeePaise,
			PlatformFeePaise: q.Bill.PlatformFeePaise, TaxPaise: q.Bill.TaxPaise, TipPaise: q.Bill.TipPaise,
			DiscountPaise: q.Bill.DiscountPaise, TotalPaise: q.Bill.TotalPaise,
			SmallCartFeePaise: q.Bill.SmallCartFeePaise, SurgeFeePaise: q.Bill.SurgeFeePaise, SurgeReason: q.Bill.SurgeReason,
			FoodTaxPaise: q.Bill.FoodTaxPaise, RestaurantDiscountPaise: q.Bill.RestaurantDiscountPaise, CouponCode: q.Bill.CouponCode,
			PaymentMethod: r.PaymentMethod, DeliveryAddress: strings.TrimSpace(r.Address.Text),
			DeliveryLat: r.Address.Lat, DeliveryLng: r.Address.Lng, DeliveryNote: strings.TrimSpace(r.DeliveryNote),
			DistanceM: int32(q.Bill.DistanceM), DeliveryOtp: dOTP, PickupOtp: pOTP, IdempotencyKey: r.IdempotencyKey,
			EtaMinutes: int32(q.EtaMinutes), TravelMinutes: int32(q.travelMinutes),
			Fulfilment: r.Fulfilment, ScheduledFor: r.ScheduledFor, ReleaseAt: release,
			ReceiverName: to.Name, ReceiverPhone: to.Phone, GiftMessage: to.Message, HideBill: to.HideBill, TrackToken: track,
			ZoneID: q.zone, MembershipID: membership, MemberSavingPaise: q.Bill.MemberSavingPaise, DeliveryDiscountPaise: q.Bill.DeliveryDiscountPaise,
		})
		if errors.Is(err, pgx.ErrNoRows) {
			// Lost a race with a retry of the same request.
			id, err = qtx.GetOrderIDByIdempotencyKey(ctx, ordersdb.GetOrderIDByIdempotencyKeyParams{CustomerID: customerID, IdempotencyKey: r.IdempotencyKey})
			orderID = id
			return err
		}
		if err != nil {
			return err
		}
		orderID = id
		items := make([]ordersdb.InsertOrderItemsParams, len(q.Lines))
		for i, l := range q.Lines {
			items[i] = ordersdb.InsertOrderItemsParams{
				OrderID: id, LineNo: int32(i + 1), ItemID: l.ItemID, Name: l.Name,
				UnitPricePaise: l.UnitPricePaise, Quantity: int32(l.Quantity), IsVeg: l.IsVeg,
				Options: l.Options, AddonIds: l.AddonIDs, ForName: l.ForName,
				MemberID: uuid.NullUUID{UUID: l.memberID, Valid: l.memberID != uuid.Nil},
			}
			if l.VariantID != nil {
				items[i].VariantID = uuid.NullUUID{UUID: *l.VariantID, Valid: true}
			}
		}
		if _, err := qtx.InsertOrderItems(ctx, items); err != nil {
			return err
		}
		if r.group != nil {
			n, err := qtx.MarkGroupOrdered(ctx, ordersdb.MarkGroupOrderedParams{ID: r.group.ID, OrderID: uuid.NullUUID{UUID: id, Valid: true}, HostID: customerID, Version: r.group.Version})
			if err != nil {
				return err
			}
			if n == 0 {
				return errGroupChanged
			}
			if err := groupChanged(ctx, qtx, *r.group); err != nil {
				return err
			}
		}
		if q.coupon != nil {
			if err := qtx.InsertRedemption(ctx, ordersdb.InsertRedemptionParams{
				OrderID: id, CouponID: q.coupon.ID, CustomerID: customerID, DiscountPaise: q.Bill.DiscountPaise - q.Bill.MemberSavingPaise,
			}); err != nil {
				return err
			}
		}
		if err := qtx.InsertStatusEvent(ctx, ordersdb.InsertStatusEventParams{
			OrderID: id, ToStatus: status, ActorRole: ActorCustomer, ActorID: uuid.NullUUID{UUID: customerID, Valid: true},
		}); err != nil {
			return err
		}
		switch r.PaymentMethod {
		case "online":
			return nil // nothing to announce until it is paid
		case "wallet":
			err := s.pay.PayFromWallet(ctx, tx, customerID, id, q.Bill.TotalPaise, code[:3]+"-"+code[3:])
			if errors.Is(err, payments.ErrWalletLow) {
				return errWalletLow
			}
			if err != nil {
				return err
			}
			if err := qtx.UpdateOrderStatus(ctx, ordersdb.UpdateOrderStatusParams{ID: id, Status: status, PaymentStatus: pgtype.Text{String: "paid", Valid: true}}); err != nil {
				return err
			}
		}
		o, err := qtx.GetOrder(ctx, id)
		if err != nil {
			return err
		}
		return announce(ctx, qtx, o)
	})
	if err != nil {
		return nil, err
	}
	return s.view(ctx, orderID, ActorCustomer)
}

// ---------- reading ----------

// OrderView is an order as one party may see it. OTPs and the exact address
// are only filled in for the party that needs them.
type OrderView struct {
	ID             uuid.UUID   `json:"id"`
	Code           string      `json:"code"`
	Status         string      `json:"status"`
	RestaurantID   uuid.UUID   `json:"restaurant_id"`
	RestaurantName string      `json:"restaurant_name"`
	RestaurantLat  float64     `json:"restaurant_lat"`
	RestaurantLng  float64     `json:"restaurant_lng"`
	Items          []QuoteLine `json:"items"`
	Bill           Bill        `json:"bill"`
	PaymentMethod  string      `json:"payment_method"`
	PaymentStatus  string      `json:"payment_status"`
	// delivery, pickup (the customer collects at the counter), or restaurant
	// (a party the restaurant brings itself, #43).
	Fulfilment string `json:"fulfilment"`
	// PartyID is the party order this came from.
	PartyID *uuid.UUID `json:"party_id,omitempty"`
	// ScheduledFor is the start of the half-hour slot the customer picked.
	ScheduledFor *time.Time `json:"scheduled_for,omitempty"`
	// Receiver is set when the order is for someone else. The restaurant only
	// learns that the bill stays out of the bag.
	Receiver *Receiver `json:"receiver,omitempty"`
	HideBill bool      `json:"hide_bill,omitempty"`
	// TrackURL is the receiver's tracking link, for the customer to share.
	TrackURL        string     `json:"track_url,omitempty"`
	DeliveryAddress string     `json:"delivery_address,omitempty"`
	DeliveryLat     float64    `json:"delivery_lat,omitempty"`
	DeliveryLng     float64    `json:"delivery_lng,omitempty"`
	DeliveryNote    string     `json:"delivery_note,omitempty"`
	DeliveryOTP     string     `json:"delivery_otp,omitempty"`
	PickupOTP       string     `json:"pickup_otp,omitempty"`
	PrepTimeMinutes *int32     `json:"prep_time_minutes,omitempty"`
	RiderID         *uuid.UUID `json:"rider_id,omitempty"`
	CancelReason    string     `json:"cancel_reason,omitempty"`
	// Online orders: pay by this time or the order is cancelled.
	PaymentExpiresAt *time.Time `json:"payment_expires_at,omitempty"`
	RefundTo         string     `json:"refund_to,omitempty"`
	PlacedAt         time.Time  `json:"placed_at"`
	AcceptedAt       *time.Time `json:"accepted_at,omitempty"`
	ReadyAt          *time.Time `json:"ready_at,omitempty"`
	PickedUpAt       *time.Time `json:"picked_up_at,omitempty"`
	DeliveredAt      *time.Time `json:"delivered_at,omitempty"`
	ClosedAt         *time.Time `json:"closed_at,omitempty"`
	// ArriveBy is the honest promise for an open order: placed + ETA, moved
	// to accepted + the restaurant's prep time + travel once it accepts.
	ArriveBy *time.Time `json:"arrive_by,omitempty"`
	// Customer only: whether the Cancel button works now, and until when for
	// an accepted order (the free-cancel time).
	CanCancel   bool       `json:"can_cancel,omitempty"`
	CancelUntil *time.Time `json:"cancel_until,omitempty"`
	// Cancelled/rejected: who caused it and what that meant for the money.
	Fault                  string        `json:"fault,omitempty"`
	RefundPaise            int64         `json:"refund_paise,omitempty"`
	RestaurantCompensated  bool          `json:"restaurant_compensated,omitempty"`
	RestaurantPenaltyPaise int64         `json:"restaurant_penalty_paise,omitempty"`
	History                []StatusEvent `json:"history,omitempty"`
	// Split is each person's part of a group order (customer only).
	Split []Share `json:"split,omitempty"`
	// Admin only.
	CustomerID *uuid.UUID `json:"customer_id,omitempty"`
	customerID uuid.UUID
}

// arriveBy is the promised delivery time of an open order.
func arriveBy(o ordersdb.OrdersOrder) *time.Time {
	if o.EtaMinutes == 0 || !IsOpen(o.Status) {
		return nil
	}
	t := o.PlacedAt.Add(time.Duration(o.EtaMinutes) * time.Minute)
	if o.AcceptedAt != nil && o.PrepTimeMinutes.Valid {
		t = o.AcceptedAt.Add(time.Duration(o.PrepTimeMinutes.Int32+o.TravelMinutes) * time.Minute)
	}
	if o.PartyID.Valid {
		return o.ScheduledFor // a party starts on time
	}
	if o.ScheduledFor != nil && t.Before(o.ScheduledFor.Add(SlotLength)) {
		t = o.ScheduledFor.Add(SlotLength) // promised within the slot
	}
	return &t
}

// StatusEvent is one step in the order's history.
type StatusEvent struct {
	Status string    `json:"status"`
	By     string    `json:"by"`
	Note   string    `json:"note,omitempty"`
	At     time.Time `json:"at"`
}

func toView(o ordersdb.OrdersOrder, items []ordersdb.OrdersOrderItem, actor string) OrderView {
	v := OrderView{
		ID: o.ID, Code: o.Code, Status: o.Status, RestaurantID: o.RestaurantID, RestaurantName: o.RestaurantName,
		RestaurantLat: o.RestaurantLat, RestaurantLng: o.RestaurantLng,
		Bill: Bill{
			ItemsTotalPaise: o.ItemsTotalPaise, DeliveryFeePaise: o.DeliveryFeePaise, PlatformFeePaise: o.PlatformFeePaise,
			TaxPaise: o.TaxPaise, TipPaise: o.TipPaise, DiscountPaise: o.DiscountPaise, TotalPaise: o.TotalPaise, DistanceM: int(o.DistanceM),
			SmallCartFeePaise: o.SmallCartFeePaise, SurgeFeePaise: o.SurgeFeePaise, SurgeReason: o.SurgeReason,
			FoodTaxPaise: o.FoodTaxPaise, RestaurantDiscountPaise: o.RestaurantDiscountPaise, CouponCode: o.CouponCode,
			MemberSavingPaise: o.MemberSavingPaise, DeliveryDiscountPaise: o.DeliveryDiscountPaise,
		},
		PaymentMethod: o.PaymentMethod, PaymentStatus: o.PaymentStatus, CancelReason: o.CancelReason,
		PaymentExpiresAt: o.PaymentExpiresAt, RefundTo: o.RefundTo,
		PlacedAt: o.PlacedAt, AcceptedAt: o.AcceptedAt, ReadyAt: o.ReadyAt, PickedUpAt: o.PickedUpAt,
		DeliveredAt: o.DeliveredAt, ClosedAt: o.ClosedAt, Items: []QuoteLine{}, customerID: o.CustomerID,
		Fulfilment: o.Fulfilment, ScheduledFor: o.ScheduledFor, HideBill: o.HideBill,
		ArriveBy: arriveBy(o), Fault: o.Fault, RefundPaise: o.RefundPaise,
	}
	if o.PrepTimeMinutes.Valid {
		p := o.PrepTimeMinutes.Int32
		v.PrepTimeMinutes = &p
	}
	if o.PartyID.Valid {
		v.PartyID = &o.PartyID.UUID
	}
	if o.RiderID.Valid {
		r := o.RiderID.UUID
		v.RiderID = &r
	}
	for _, it := range items {
		line := QuoteLine{LineNo: it.LineNo, ItemID: it.ItemID, Name: it.Name, UnitPricePaise: it.UnitPricePaise, Quantity: int(it.Quantity), IsVeg: it.IsVeg,
			Options: it.Options, AddonIDs: it.AddonIds, ForName: it.ForName, memberID: it.MemberID.UUID}
		if it.VariantID.Valid {
			vid := it.VariantID.UUID
			line.VariantID = &vid
		}
		if line.AddonIDs == nil {
			line.AddonIDs = []uuid.UUID{}
		}
		v.Items = append(v.Items, line)
	}
	if actor == ActorCustomer {
		v.Split = splitBill(v.Items, o.TotalPaise)
	}
	if o.ReceiverName != "" && actor != ActorRestaurant {
		v.Receiver = &Receiver{Name: o.ReceiverName, HideBill: o.HideBill}
		if actor != ActorRider || IsOpen(o.Status) {
			v.Receiver.Phone = o.ReceiverPhone // the rider may need to call, only until it's delivered
		}
		if actor == ActorCustomer {
			v.Receiver.Message = o.GiftMessage
		}
	}
	switch actor {
	case ActorCustomer:
		v.DeliveryAddress, v.DeliveryLat, v.DeliveryLng, v.DeliveryNote = o.DeliveryAddress, o.DeliveryLat, o.DeliveryLng, o.DeliveryNote
		v.DeliveryOTP = o.DeliveryOtp
	case ActorRider:
		v.DeliveryAddress, v.DeliveryLat, v.DeliveryLng, v.DeliveryNote = o.DeliveryAddress, o.DeliveryLat, o.DeliveryLng, o.DeliveryNote
		v.PickupOTP = o.PickupOtp
	case ActorAdmin:
		v.DeliveryAddress, v.DeliveryLat, v.DeliveryLng, v.DeliveryNote = o.DeliveryAddress, o.DeliveryLat, o.DeliveryLng, o.DeliveryNote
	case ActorRestaurant:
		v.DeliveryNote = o.DeliveryNote // cooking notes are useful; the address is not theirs to see
		if o.Fulfilment == ByRestaurant {
			v.DeliveryAddress, v.DeliveryLat, v.DeliveryLng = o.DeliveryAddress, o.DeliveryLat, o.DeliveryLng // they take it there
		}
	}
	if actor == ActorAdmin {
		cid := o.CustomerID
		v.CustomerID = &cid
	}
	if actor == ActorAdmin || actor == ActorRestaurant {
		v.RestaurantCompensated, v.RestaurantPenaltyPaise = o.RestaurantCompensated, o.RestaurantPenaltyPaise
	}
	return v
}

// views turns a page of orders into views with exactly one query for all items.
func (s *Service) views(ctx context.Context, os []ordersdb.OrdersOrder, actor string) ([]OrderView, error) {
	ids := make([]uuid.UUID, len(os))
	for i, o := range os {
		ids[i] = o.ID
	}
	items, err := s.q.ListItemsForOrders(ctx, ids)
	if err != nil {
		return nil, err
	}
	byOrder := map[uuid.UUID][]ordersdb.OrdersOrderItem{}
	for _, it := range items {
		byOrder[it.OrderID] = append(byOrder[it.OrderID], it)
	}
	out := make([]OrderView, len(os))
	for i, o := range os {
		out[i] = toView(o, byOrder[o.ID], actor)
		if actor == ActorCustomer {
			g := s.Safeguards(ctx)
			if o.TrackToken.Valid {
				out[i].TrackURL = s.webURL + "/t/" + o.TrackToken.String
			}
			out[i].CanCancel = customerCanCancel(o, g, time.Now())
			if out[i].CanCancel {
				out[i].CancelUntil = cancelDeadline(o, g)
			}
		}
	}
	return out, nil
}

func (s *Service) view(ctx context.Context, id uuid.UUID, actor string) (*OrderView, error) {
	o, err := s.q.GetOrder(ctx, id)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, errNotFound
	}
	if err != nil {
		return nil, err
	}
	vs, err := s.views(ctx, []ordersdb.OrdersOrder{o}, actor)
	if err != nil {
		return nil, err
	}
	evs, err := s.q.ListStatusEvents(ctx, id)
	if err != nil {
		return nil, err
	}
	v := vs[0]
	for _, e := range evs {
		v.History = append(v.History, StatusEvent{Status: e.ToStatus, By: e.ActorRole, Note: e.Note, At: e.At})
	}
	return &v, nil
}

// Get returns an order if the caller is allowed to see it.
func (s *Service) Get(ctx context.Context, c *auth.Claims, id uuid.UUID) (*OrderView, error) {
	o, err := s.q.GetOrder(ctx, id)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, errNotFound
	}
	if err != nil {
		return nil, err
	}
	actor := actorFor(c)
	if !mayView(c, actor, o) {
		return nil, errNotFound // don't reveal that the order exists
	}
	return s.view(ctx, id, actor)
}

func mayView(c *auth.Claims, actor string, o ordersdb.OrdersOrder) bool {
	uid, _ := c.UserID()
	switch actor {
	case ActorCustomer:
		return o.CustomerID == uid
	case ActorRestaurant:
		// Unpaid online orders aren't the restaurant's business yet.
		// Nor are orders for a later slot, until it's time to cook.
		return o.Status != StatusAwaitingPayment && o.Status != StatusScheduled && c.WorksAt(o.RestaurantID)
	case ActorRider:
		return o.RiderID.Valid && o.RiderID.UUID == uid
	case ActorAdmin:
		return c.Staff(auth.RoleStaffOps, auth.RoleStaffSupport, auth.RoleStaffFinance)
	}
	return false
}

// ListMine returns the customer's orders, newest first, 20 per page.
func (s *Service) ListMine(ctx context.Context, customerID uuid.UUID, before *time.Time) ([]OrderView, error) {
	os, err := s.q.ListCustomerOrders(ctx, ordersdb.ListCustomerOrdersParams{CustomerID: customerID, Before: before, MaxResults: 20})
	if err != nil {
		return nil, err
	}
	return s.views(ctx, os, ActorCustomer)
}

// RestaurantBoard returns the restaurant's open orders, oldest first.
func (s *Service) RestaurantBoard(ctx context.Context, c *auth.Claims, restaurantID uuid.UUID) ([]OrderView, error) {
	if !c.WorksAt(restaurantID) {
		return nil, errForbidden
	}
	os, err := s.q.ListRestaurantOpenOrders(ctx, restaurantID)
	if err != nil {
		return nil, err
	}
	return s.views(ctx, os, ActorRestaurant)
}

// RiderTrips returns the rider's current orders.
func (s *Service) RiderTrips(ctx context.Context, riderID uuid.UUID) ([]OrderView, error) {
	os, err := s.q.ListRiderOpenOrders(ctx, uuid.NullUUID{UUID: riderID, Valid: true})
	if err != nil {
		return nil, err
	}
	return s.views(ctx, os, ActorRider)
}

// ---------- changing status ----------

// Change is one requested status change.
type Change struct {
	To          string
	PrepMinutes int    // accept
	Reason      string // reject, cancel
	OTP         string // handover (pickup OTP) and delivery (delivery OTP)
	// RefundTo is where a paid order's money goes on cancel: source (the
	// card/UPI it came from) or wallet (instant). Default source.
	RefundTo string
	// Fault: who caused it, for admin cancels (customer, restaurant, rider, platform).
	Fault string
}

// Transition applies a status change after checking who is asking and whether
// the order is in a state that allows it. Each change is one transaction with
// a history row and an outbox event.
func (s *Service) Transition(ctx context.Context, c *auth.Claims, id uuid.UUID, ch Change) (*OrderView, error) {
	uid, _ := c.UserID()
	return s.transition(ctx, c, actorFor(c), uid, id, ch)
}

// ReasonCustomerUnreachable is the cancel reason when the rider waited at
// the door, called, took a photo and still couldn't hand over (#24).
const ReasonCustomerUnreachable = "customer_unreachable"

// Undeliverable closes a picked-up order the rider couldn't hand over
// because the customer didn't answer. Dispatch calls it after its own
// checks (wait time, calls, photo). The customer is at fault: no refund,
// the restaurant is paid for the food and the rider for the trip.
func (s *Service) Undeliverable(ctx context.Context, id, riderID uuid.UUID) (*OrderView, error) {
	return s.transition(ctx, nil, ActorSystem, riderID, id, Change{To: StatusCancelled, Reason: ReasonCustomerUnreachable})
}

// transition does the work of Transition. c is nil for system changes.
func (s *Service) transition(ctx context.Context, c *auth.Claims, actor string, uid, id uuid.UUID, ch Change) (*OrderView, error) {
	refunded := false
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		qtx := s.q.WithTx(tx)
		o, err := qtx.GetOrderForUpdate(ctx, id)
		if errors.Is(err, pgx.ErrNoRows) {
			return errNotFound
		}
		if err != nil {
			return err
		}
		if c != nil && !mayView(c, actor, o) {
			return errNotFound
		}
		if c == nil && ch.Reason == ReasonCustomerUnreachable && (o.Status != StatusPickedUp || !o.RiderID.Valid || o.RiderID.UUID != uid) {
			return errNotAllowed
		}
		if o.Fulfilment != Delivery && ch.To == StatusPickedUp {
			ch.To = StatusDelivered // handed to the customer, not to a rider
		}
		if !canMove(o.Fulfilment, o.Status, ch.To, actor) {
			return errNotAllowed
		}
		p := ordersdb.UpdateOrderStatusParams{ID: id, Status: ch.To}
		switch ch.To {
		case StatusAccepted:
			if ch.PrepMinutes < 5 || ch.PrepMinutes > 120 {
				return invalid("prep time must be 5 to 120 minutes")
			}
			p.PrepTimeMinutes = pgtype.Int4{Int32: int32(ch.PrepMinutes), Valid: true}
		case StatusRejected, StatusCancelled:
			reason := strings.TrimSpace(ch.Reason)
			if reason == "" || len(reason) > 200 {
				return invalid("a reason (up to 200 characters) is required")
			}
			p.CancelReason = pgtype.Text{String: reason, Valid: true}
			g := s.Safeguards(ctx)
			if actor == ActorCustomer && !customerCanCancel(o, g, time.Now()) {
				return errKitchenStarted
			}
			fault, err := faultFor(actor, ch.To, ch.Fault)
			if err != nil {
				return err
			}
			// A customer cancelling within the free-cancel time hasn't cost anyone food.
			started := kitchenStarted(o.Status) && actor != ActorCustomer
			st := Settle(o, fault, started, g)
			p.Fault = pgtype.Text{String: st.Fault, Valid: true}
			p.RefundPaise = pgtype.Int8{Int64: st.RefundPaise, Valid: true}
			p.RestaurantCompensated = pgtype.Bool{Bool: st.RestaurantCompensated, Valid: true}
			p.RestaurantPenaltyPaise = pgtype.Int8{Int64: st.RestaurantPenaltyPaise, Valid: true}
			if st.RefundPaise > 0 {
				if ch.RefundTo != "" && ch.RefundTo != payments.ToSource && ch.RefundTo != payments.ToWallet {
					return invalid("refund_to must be source or wallet")
				}
				dest, err := s.pay.Refund(ctx, tx, payments.RefundRequest{
					OrderID: id, CustomerID: o.CustomerID, Code: o.Code, AmountPaise: st.RefundPaise,
					Method: o.PaymentMethod, Destination: ch.RefundTo, Reason: reason,
				})
				if err != nil {
					return err
				}
				refunded = true
				p.PaymentStatus = pgtype.Text{String: "refunded", Valid: true}
				p.RefundTo = pgtype.Text{String: dest, Valid: true}
			}
		case StatusPickedUp:
			if !o.RiderID.Valid {
				return errNoRider
			}
			if ch.OTP != o.PickupOtp {
				return errWrongOTP
			}
		case StatusDelivered:
			if actor != ActorAdmin && ch.OTP != o.DeliveryOtp {
				return errWrongOTP
			}
			if o.PaymentMethod == "cod" {
				p.PaymentStatus = pgtype.Text{String: "paid", Valid: true} // cash collected at the door
			}
		}
		if err := qtx.UpdateOrderStatus(ctx, p); err != nil {
			return err
		}
		if err := qtx.InsertStatusEvent(ctx, ordersdb.InsertStatusEventParams{
			OrderID: id, FromStatus: pgtype.Text{String: o.Status, Valid: true}, ToStatus: ch.To,
			ActorRole: actor, ActorID: uuid.NullUUID{UUID: uid, Valid: uid != uuid.Nil}, Note: strings.TrimSpace(ch.Reason),
		}); err != nil {
			return err
		}
		updated, err := qtx.GetOrder(ctx, id)
		if err != nil {
			return err
		}
		if updated.Status == StatusDelivered {
			if err := s.rewardReferral(ctx, tx, updated); err != nil {
				return err
			}
		}
		if updated.Status == StatusPlaced {
			return outbox(ctx, qtx, TopicOrderPlaced, updated) // a scheduled order reaching the kitchen
		}
		return outbox(ctx, qtx, TopicOrderStatusChanged, updated)
	})
	if err != nil {
		return nil, err
	}
	if refunded {
		s.pay.Kick() // send a refund to source now rather than in 30 s
	}
	return s.view(ctx, id, actor)
}

// AssignRider records the rider dispatch chose. Called by the dispatch service.
func (s *Service) AssignRider(ctx context.Context, id, riderID uuid.UUID) error {
	return pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		qtx := s.q.WithTx(tx)
		o, err := qtx.GetOrderForUpdate(ctx, id)
		if errors.Is(err, pgx.ErrNoRows) {
			return errNotFound
		}
		if err != nil {
			return err
		}
		if o.Status != StatusAccepted && o.Status != StatusReady {
			return errNotAllowed
		}
		if o.RiderID.Valid && o.RiderID.UUID != riderID {
			return newErr(http.StatusConflict, "already_assigned", "another delivery partner has this order")
		}
		if err := qtx.AssignRider(ctx, ordersdb.AssignRiderParams{ID: id, RiderID: uuid.NullUUID{UUID: riderID, Valid: true}}); err != nil {
			return err
		}
		if err := qtx.InsertStatusEvent(ctx, ordersdb.InsertStatusEventParams{
			OrderID: id, FromStatus: pgtype.Text{String: o.Status, Valid: true}, ToStatus: o.Status,
			ActorRole: ActorSystem, ActorID: uuid.NullUUID{UUID: riderID, Valid: true}, Note: "rider assigned",
		}); err != nil {
			return err
		}
		updated, err := qtx.GetOrder(ctx, id)
		if err != nil {
			return err
		}
		return outbox(ctx, qtx, TopicOrderStatusChanged, updated)
	})
}

// UnassignRider takes the order back from a rider before pickup, when ops
// reassigns it (#30). Dispatch then offers it to other riders.
func (s *Service) UnassignRider(ctx context.Context, id, riderID uuid.UUID, note string) error {
	return pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		qtx := s.q.WithTx(tx)
		o, err := qtx.GetOrderForUpdate(ctx, id)
		if errors.Is(err, pgx.ErrNoRows) {
			return errNotFound
		}
		if err != nil {
			return err
		}
		if (o.Status != StatusAccepted && o.Status != StatusReady) || !o.RiderID.Valid || o.RiderID.UUID != riderID {
			return errNotAllowed
		}
		if err := qtx.AssignRider(ctx, ordersdb.AssignRiderParams{ID: id}); err != nil {
			return err
		}
		if note = strings.TrimSpace(note); note == "" {
			note = "rider reassigned"
		}
		if err := qtx.InsertStatusEvent(ctx, ordersdb.InsertStatusEventParams{
			OrderID: id, FromStatus: pgtype.Text{String: o.Status, Valid: true}, ToStatus: o.Status,
			ActorRole: ActorAdmin, ActorID: uuid.NullUUID{UUID: riderID, Valid: true}, Note: note,
		}); err != nil {
			return err
		}
		updated, err := qtx.GetOrder(ctx, id)
		if err != nil {
			return err
		}
		return outbox(ctx, qtx, TopicOrderStatusChanged, updated)
	})
}

// Event is the payload published to Kafka for every order change.
type Event struct {
	OrderID       uuid.UUID  `json:"order_id"`
	Code          string     `json:"code"`
	Status        string     `json:"status"`
	CustomerID    uuid.UUID  `json:"customer_id"`
	RestaurantID  uuid.UUID  `json:"restaurant_id"`
	RiderID       *uuid.UUID `json:"rider_id,omitempty"`
	RestaurantLat float64    `json:"restaurant_lat"`
	RestaurantLng float64    `json:"restaurant_lng"`
	DeliveryLat   float64    `json:"delivery_lat"`
	DeliveryLng   float64    `json:"delivery_lng"`
	PrepMinutes   *int32     `json:"prep_time_minutes,omitempty"`
	// Added in #49, for dispatch: when the food should be ready and when the
	// customer was told it arrives.
	ReadyBy  *time.Time `json:"ready_by,omitempty"`
	ArriveBy *time.Time `json:"arrive_by,omitempty"`
	// Added in #50: the delivery zone, and why there is a surge fee.
	ZoneID      *uuid.UUID `json:"zone_id,omitempty"`
	SurgeReason string     `json:"surge_reason,omitempty"`
	// The bill, so the ledger can book an order without calling back.
	ItemsTotalPaise  int64 `json:"items_total_paise"`
	DeliveryFeePaise int64 `json:"delivery_fee_paise"`
	PlatformFeePaise int64 `json:"platform_fee_paise"`
	TaxPaise         int64 `json:"tax_paise"`
	TipPaise         int64 `json:"tip_paise"`
	DiscountPaise    int64 `json:"discount_paise"`
	// Added in #21; older events have them as 0.
	SmallCartFeePaise       int64 `json:"small_cart_fee_paise"`
	SurgeFeePaise           int64 `json:"surge_fee_paise"`
	RestaurantDiscountPaise int64 `json:"restaurant_discount_paise"`
	// Added in #22: where a refund went (source or wallet).
	RefundTo string `json:"refund_to,omitempty"`
	// Added in #23 for cancelled/rejected orders: who caused it, how much went
	// back (older events: refunded = the whole total), and the restaurant's
	// compensation or penalty.
	Fault                  string `json:"fault,omitempty"`
	RefundPaise            int64  `json:"refund_paise,omitempty"`
	RestaurantCompensated  bool   `json:"restaurant_compensated,omitempty"`
	RestaurantPenaltyPaise int64  `json:"restaurant_penalty_paise,omitempty"`
	// Added in #24: customer_unreachable tells the ledger to pay the rider
	// for a trip that ended at a closed door.
	CancelReason string `json:"cancel_reason,omitempty"`
	// Added in #25: GST on the food alone (section 9(5)), for GST returns.
	FoodTaxPaise  int64  `json:"food_tax_paise"`
	TotalPaise    int64  `json:"total_paise"`
	PaymentMethod string `json:"payment_method"`
	PaymentStatus string `json:"payment_status"`
	// Added in #35-#37. Pickup orders have no rider; older events have "".
	// "restaurant" (#43): a party the restaurant brings itself, no rider either.
	Fulfilment   string     `json:"fulfilment,omitempty"`
	ScheduledFor *time.Time `json:"scheduled_for,omitempty"`
	// Added in #40: the part of the discount a membership gave.
	MemberSavingPaise int64 `json:"member_saving_paise,omitempty"`
	// Added in #43: the party this order came from.
	PartyID *uuid.UUID `json:"party_id,omitempty"`
	At      time.Time  `json:"at"`
}

func outbox(ctx context.Context, q *ordersdb.Queries, topic string, o ordersdb.OrdersOrder) error {
	if err := queuePos(ctx, q, o); err != nil {
		return err
	}
	e := Event{
		OrderID: o.ID, Code: o.Code, Status: o.Status, CustomerID: o.CustomerID, RestaurantID: o.RestaurantID,
		RestaurantLat: o.RestaurantLat, RestaurantLng: o.RestaurantLng, DeliveryLat: o.DeliveryLat, DeliveryLng: o.DeliveryLng,
		ItemsTotalPaise: o.ItemsTotalPaise, DeliveryFeePaise: o.DeliveryFeePaise, PlatformFeePaise: o.PlatformFeePaise,
		TaxPaise: o.TaxPaise, FoodTaxPaise: o.FoodTaxPaise, TipPaise: o.TipPaise, DiscountPaise: o.DiscountPaise,
		SmallCartFeePaise: o.SmallCartFeePaise, SurgeFeePaise: o.SurgeFeePaise, RestaurantDiscountPaise: o.RestaurantDiscountPaise,
		RefundTo: o.RefundTo, Fault: o.Fault, RefundPaise: o.RefundPaise, CancelReason: o.CancelReason,
		RestaurantCompensated: o.RestaurantCompensated, RestaurantPenaltyPaise: o.RestaurantPenaltyPaise,
		TotalPaise: o.TotalPaise, PaymentMethod: o.PaymentMethod, PaymentStatus: o.PaymentStatus, At: o.UpdatedAt,
		Fulfilment: o.Fulfilment, ScheduledFor: o.ScheduledFor, MemberSavingPaise: o.MemberSavingPaise,
	}
	if o.PartyID.Valid {
		e.PartyID = &o.PartyID.UUID
	}
	if o.RiderID.Valid {
		r := o.RiderID.UUID
		e.RiderID = &r
	}
	if o.PrepTimeMinutes.Valid {
		p := o.PrepTimeMinutes.Int32
		e.PrepMinutes = &p
	}
	if e.ReadyBy = o.ReadyAt; e.ReadyBy == nil && o.AcceptedAt != nil && o.PrepTimeMinutes.Valid {
		t := o.AcceptedAt.Add(time.Duration(o.PrepTimeMinutes.Int32) * time.Minute)
		e.ReadyBy = &t
	}
	e.ArriveBy = arriveBy(o)
	if o.ZoneID.Valid {
		e.ZoneID = &o.ZoneID.UUID
	}
	e.SurgeReason = o.SurgeReason
	b, err := json.Marshal(e)
	if err != nil {
		return err
	}
	return q.InsertOutbox(ctx, ordersdb.InsertOutboxParams{Topic: topic, Key: o.ID.String(), Payload: b})
}

// Letters and digits that can't be confused when read aloud or on a small screen.
const codeAlphabet = "ACDEFGHJKMNPQRTUVWXY34679"

func randomString(alphabet string, n int) (string, error) {
	b := make([]byte, n)
	max := big.NewInt(int64(len(alphabet)))
	for i := range b {
		x, err := rand.Int(rand.Reader, max)
		if err != nil {
			return "", err
		}
		b[i] = alphabet[x.Int64()]
	}
	return string(b), nil
}

// AdminFilter narrows the admin order list. Zero values mean "any".
type AdminFilter struct {
	Status       string
	RestaurantID uuid.UUID
	Code         string
}

// AdminList is every order, newest first, for the admin panel.
func (s *Service) AdminList(ctx context.Context, f AdminFilter, p httpx.Page) ([]OrderView, bool, error) {
	arg := ordersdb.AdminListOrdersParams{MaxResults: int32(p.Limit + 1), Skip: int32(p.Offset)}
	if f.Status != "" {
		arg.Status = pgtype.Text{String: f.Status, Valid: true}
	}
	if f.RestaurantID != uuid.Nil {
		arg.RestaurantID = uuid.NullUUID{UUID: f.RestaurantID, Valid: true}
	}
	if f.Code != "" {
		arg.Code = pgtype.Text{String: strings.ToUpper(strings.TrimSpace(f.Code)), Valid: true}
	}
	rows, err := s.q.AdminListOrders(ctx, arg)
	if err != nil {
		return nil, false, err
	}
	rows, more := httpx.Trim(rows, p)
	vs, err := s.views(ctx, rows, ActorAdmin)
	return vs, more, err
}

// Pricing is the fee rules in force now.
func (s *Service) Pricing(ctx context.Context) Pricing { return s.pricing.Get(ctx) }

// SetPricing saves new fee rules from an admin. Only the admin-managed fields
// change; the rest stay at their built-in values.
func (s *Service) SetPricing(ctx context.Context, p Pricing, by uuid.UUID) (Pricing, error) {
	cur := s.pricing.Get(ctx)
	cur.BaseDeliveryPaise, cur.BaseDistanceKm, cur.PerKmPaise = p.BaseDeliveryPaise, p.BaseDistanceKm, p.PerKmPaise
	cur.MaxDeliveryPaise, cur.PlatformFeePaise, cur.MaxDistanceM = p.MaxDeliveryPaise, p.PlatformFeePaise, p.MaxDistanceM
	cur.SmallCartBelowPaise, cur.SmallCartFeePaise = p.SmallCartBelowPaise, p.SmallCartFeePaise
	cur.SurgeOn, cur.SurgeFeePaise, cur.SurgeReason = p.SurgeOn, p.SurgeFeePaise, p.SurgeReason
	if err := s.pricing.Put(ctx, cur, by); err != nil {
		if errors.Is(err, settings.ErrInvalid) {
			return cur, invalid(strings.TrimPrefix(err.Error(), settings.ErrInvalid.Error()+": "))
		}
		return cur, err
	}
	return cur, nil
}
