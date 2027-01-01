// Package ledger keeps the money records: a double-entry journal in integer
// paise. Each business event becomes one entry whose postings sum to zero
// (the database refuses anything else), and postings are never changed.
//
// Chart of accounts (codes):
//
//	platform:gateway        asset      money held by the payment gateway for us
//	platform:commission     revenue    restaurant commission
//	platform:delivery_fees  revenue    delivery fees paid by customers
//	platform:platform_fees  revenue    platform fees paid by customers
//	platform:gst_output     liability  GST collected, owed to the government
//	platform:rider_payouts  expense    what trips cost us
//	platform:discounts      expense    platform-funded discounts
//	platform:member_fees    revenue    memberships sold (#40), without GST
//	platform:member_benefits expense   free delivery and discounts members got
//	customer:{id}:prepaid   liability  paid online, not yet delivered
//	customer:{id}:wallet    liability  wallet balance (refunds in, wallet payments out)
//	restaurant:{id}:payable liability  owed to the restaurant
//	rider:{id}:payable      liability  owed to the rider (trip pay and tips)
//	rider:{id}:cash         asset      COD cash the rider collected for us
//	rider:{id}:advance      asset      pay lent in advance, taken back from earnings (#52)
//	platform:bank           asset      our bank account (payouts go out of it)
//	platform:tds_payable    liability  income tax withheld from restaurant payouts
//	platform:tcs_payable    liability  GST TCS withheld from restaurant payouts
//
// Rider cash deposits and bonuses arrive from dispatch (#24); weekly
// restaurant payouts and commission invoices are in settle.go (#25).
package ledger

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/kaushik199501/food-delivery-app/backend/internal/ledger/ledgerdb"
	"github.com/kaushik199501/food-delivery-app/backend/internal/platform/settings"
)

// Entry kinds. One of each per order at most.
const (
	KindPaymentCaptured = "payment_captured"
	KindOrderDelivered  = "order_delivered"
	KindRiderPayout     = "rider_payout"
	KindRefund          = "refund"
	// Added in #23 for orders that fail after the kitchen started.
	KindCancellationKept  = "cancellation_kept" // customer's fault: what they paid is kept
	KindCompensation      = "restaurant_compensation"
	KindRestaurantPenalty = "restaurant_penalty"
	// Added in #24 for rider money from dispatch. The entry's order_id holds
	// the deposit or bonus id (unique), so each is booked once.
	KindCashDeposit    = "rider_cash_deposit"
	KindRiderIncentive = "rider_incentive"
	// Added in #25: a weekly restaurant payout (order_id holds the payout id).
	KindRestaurantPayout = "restaurant_payout"
	// Added in #40: a membership sold, and one refunded (order_id holds its id).
	KindMembershipSold   = "membership_sold"
	KindMembershipRefund = "membership_refund"
	// Added in #41 and #42 (order_id holds the credit or card id).
	KindReferralCredit   = "referral_credit"
	KindGiftCardSold     = "gift_card_sold"
	KindGiftCardRefund   = "gift_card_refund"
	KindGiftCardRedeemed = "gift_card_redeemed"
	KindGiftCardExpired  = "gift_card_expired"
	// Party orders (#43).
	KindPartyDeposit       = "party_deposit"
	KindPartyBalance       = "party_balance"
	KindPartyDepositRefund = "party_deposit_refund"
	KindPartyBalanceRefund = "party_balance_refund"
	KindPartyDepositKept   = "party_deposit_kept"
	KindAdSpend            = "ad_spend" // #46: a day of paid clicks

	KindPartyStarted = "party_started"
)

// Rules hold the commission terms. Launch defaults; a restaurant's own
// contract (commission agreed at sign-up, #18) replaces the commission rate.
type Rules struct {
	CommissionBasisPoints    int64 // share of the item total
	CommissionGSTBasisPoints int64 // GST the restaurant pays on our commission
}

// DefaultRules: 20% commission plus 18% GST on it.
func DefaultRules() Rules {
	return Rules{CommissionBasisPoints: 2000, CommissionGSTBasisPoints: 1800}
}

func pct(amount, bp int64) int64 { return (amount*bp + 5000) / 10000 }

// Trips tells the ledger what dispatch owes the rider for an order.
type Trips interface {
	Payout(ctx context.Context, orderID uuid.UUID) (riderID uuid.UUID, payoutPaise int64, err error)
}

// Service books entries and reads balances.
type Service struct {
	pool  *pgxpool.Pool
	q     *ledgerdb.Queries
	trips Trips
	rules Rules
	log   *slog.Logger

	// Settlements (#25); see SetSettlements. Nil restaurants: default commission.
	restaurants Restaurants
	payer       Payer
	finance     *settings.Store[Finance]

	// Rider payouts and advances (#52); see SetRiders.
	riders   Riders
	riderPay *settings.Store[RiderPay]

	accounts sync.Map // code -> account id; accounts never change once created
}

// NewService wires the ledger.
func NewService(pool *pgxpool.Pool, trips Trips, rules Rules, log *slog.Logger) *Service {
	q := ledgerdb.New(pool)
	fin := settings.New("finance", settings.Backend{
		Get: q.GetSetting,
		Put: func(ctx context.Context, key string, value []byte, by uuid.NullUUID) error {
			return q.PutSetting(ctx, ledgerdb.PutSettingParams{Key: key, Value: value, UpdatedBy: by})
		},
	}, DefaultFinance, 30*time.Second, log)
	pay := settings.New("rider_pay", settings.Backend{
		Get: q.GetSetting,
		Put: func(ctx context.Context, key string, value []byte, by uuid.NullUUID) error {
			return q.PutSetting(ctx, ledgerdb.PutSettingParams{Key: key, Value: value, UpdatedBy: by})
		},
	}, DefaultRiderPay, 30*time.Second, log)
	return &Service{pool: pool, q: q, trips: trips, rules: rules, log: log, finance: fin, riderPay: pay, payer: SimPayer{}}
}

// SetSettlements connects restaurant billing details (catalog) and the bank
// payout provider. Without them the default commission applies and payouts
// go through the simulated bank.
func (s *Service) SetSettlements(r Restaurants, p Payer) {
	s.restaurants = r
	if p != nil {
		s.payer = p
	}
}

// rulesFor returns the commission terms for a restaurant.
func (s *Service) rulesFor(ctx context.Context, restaurantID uuid.UUID) (Rules, error) {
	r := s.rules
	if s.restaurants == nil {
		return r, nil
	}
	b, err := s.restaurants.Billing(ctx, []uuid.UUID{restaurantID})
	if err != nil {
		return r, fmt.Errorf("ledger: commission for %s: %w", restaurantID, err)
	}
	if bi, ok := b[restaurantID]; ok && bi.CommissionBPS != nil {
		r.CommissionBasisPoints = int64(*bi.CommissionBPS)
	}
	return r, nil
}

// Account describes one account in the chart.
type Account struct {
	Code      string
	Kind      string
	OwnerType string
	OwnerID   *uuid.UUID
	Name      string
}

func platform(code, kind, name string) Account {
	return Account{Code: "platform:" + code, Kind: kind, OwnerType: "platform", Name: name}
}

func owned(ownerType string, id uuid.UUID, suffix, kind, name string) Account {
	return Account{Code: ownerType + ":" + id.String() + ":" + suffix, Kind: kind, OwnerType: ownerType, OwnerID: &id, Name: name}
}

var (
	accGateway      = platform("gateway", "asset", "Payment gateway")
	accAds          = platform("ads", "revenue", "Sponsored listings")
	accCommission   = platform("commission", "revenue", "Commission")
	accDeliveryFees = platform("delivery_fees", "revenue", "Delivery fees")
	accPlatformFees = platform("platform_fees", "revenue", "Platform fees")
	accGST          = platform("gst_output", "liability", "GST collected")
	accRiderPayouts = platform("rider_payouts", "expense", "Rider payouts")
	accDiscounts    = platform("discounts", "expense", "Discounts")
	// #23: money kept when a customer cancels after cooking started, food we
	// pay restaurants for on failed orders, and penalties restaurants pay.
	accCancellationFees  = platform("cancellation_fees", "revenue", "Kept on late cancellations")
	accCancellationCosts = platform("cancellation_costs", "expense", "Food paid for on failed orders")
	accPenalties         = platform("restaurant_penalties", "revenue", "Restaurant penalties")
	// #24: cash riders hand in, and the bonuses they earn.
	accCashDeposits    = platform("rider_cash_deposits", "asset", "Cash handed in by riders")
	accRiderIncentives = platform("rider_incentives", "expense", "Rider bonuses")
	// #25: restaurant payouts leave the bank with tax withheld.
	accBank       = platform("bank", "asset", "Bank account")
	accTDSPayable = platform("tds_payable", "liability", "TDS withheld (income tax)")
	// #40: what members pay us, and what their benefits cost us.
	accMemberFees     = platform("member_fees", "revenue", "Membership fees")
	accMemberBenefits = platform("member_benefits", "expense", "Membership benefits")
	// #41 and #42.
	accReferrals       = platform("referrals", "expense", "Invite rewards")
	accGiftCards       = platform("gift_cards", "liability", "Gift cards not used yet")
	accParties         = platform("party_deposits", "liability", "Paid for parties to come")
	accGiftCardExpired = platform("gift_cards_expired", "revenue", "Gift cards that expired")
	accTCSPayable      = platform("tcs_payable", "liability", "TCS withheld (GST)")
)

func accPrepaid(customer uuid.UUID) Account {
	return owned("customer", customer, "prepaid", "liability", "Paid online, not yet delivered")
}
func accWallet(customer uuid.UUID) Account {
	return owned("customer", customer, "wallet", "liability", "Wallet balance")
}
func accRestaurant(r uuid.UUID) Account {
	return owned("restaurant", r, "payable", "liability", "Owed to restaurant")
}
func accRiderPayable(r uuid.UUID) Account {
	return owned("rider", r, "payable", "liability", "Owed to rider")
}
func accRiderCash(r uuid.UUID) Account {
	return owned("rider", r, "cash", "asset", "Cash collected by rider")
}

// Line is one posting: positive debits the account, negative credits it.
type Line struct {
	Account Account
	Paise   int64
}

func dr(a Account, p int64) Line { return Line{a, p} }
func cr(a Account, p int64) Line { return Line{a, -p} }

// ErrUnbalanced means the lines of an entry don't sum to zero.
var ErrUnbalanced = errors.New("ledger: entry does not balance")

// Post writes one entry. It returns false, nil if an entry of this kind
// already exists for the order (a replayed event). Zero lines are dropped.
func (s *Service) Post(ctx context.Context, kind string, orderID uuid.UUID, memo string, lines []Line) (bool, error) {
	return s.PostWith(ctx, kind, orderID, memo, lines, nil)
}

// PostWith is Post plus after, which runs in the same transaction only when
// the entry is new (settlement detail rows, #25).
func (s *Service) PostWith(ctx context.Context, kind string, orderID uuid.UUID, memo string, lines []Line, after func(context.Context, *ledgerdb.Queries) error) (bool, error) {
	posted := false
	fresh := map[string]int64{}
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		var err error
		posted, err = s.postTx(ctx, s.q.WithTx(tx), kind, orderID, memo, lines, fresh)
		if err == nil && posted && after != nil {
			err = after(ctx, s.q.WithTx(tx))
		}
		return err
	})
	if err == nil {
		s.remember(fresh)
	}
	return posted && err == nil, err
}

// remember caches account ids, only from a committed transaction.
func (s *Service) remember(fresh map[string]int64) {
	for code, id := range fresh {
		s.accounts.Store(code, id)
	}
}

// postTx writes an entry inside the caller's transaction.
func (s *Service) postTx(ctx context.Context, qtx *ledgerdb.Queries, kind string, orderID uuid.UUID, memo string, lines []Line, fresh map[string]int64) (bool, error) {
	var sum int64
	kept := lines[:0:0]
	for _, l := range lines {
		sum += l.Paise
		if l.Paise != 0 {
			kept = append(kept, l)
		}
	}
	if sum != 0 {
		return false, fmt.Errorf("%w: %s for %s is off by %d paise", ErrUnbalanced, kind, orderID, sum)
	}
	if len(kept) == 0 {
		return false, nil
	}
	entryID, err := qtx.CreateEntry(ctx, ledgerdb.CreateEntryParams{Kind: kind, OrderID: uuid.NullUUID{UUID: orderID, Valid: true}, Memo: memo})
	if errors.Is(err, pgx.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	rows := make([]ledgerdb.InsertPostingsParams, len(kept))
	for i, l := range kept {
		id, err := s.accountID(ctx, qtx, l.Account, fresh)
		if err != nil {
			return false, err
		}
		rows[i] = ledgerdb.InsertPostingsParams{EntryID: entryID, AccountID: id, AmountPaise: l.Paise}
	}
	if _, err := qtx.InsertPostings(ctx, rows); err != nil {
		return false, err
	}
	return true, nil
}

func (s *Service) accountID(ctx context.Context, q *ledgerdb.Queries, a Account, fresh map[string]int64) (int64, error) {
	if id, ok := s.accounts.Load(a.Code); ok {
		return id.(int64), nil
	}
	if id, ok := fresh[a.Code]; ok {
		return id, nil
	}
	p := ledgerdb.UpsertAccountParams{Code: a.Code, Kind: a.Kind, OwnerType: a.OwnerType, Name: a.Name}
	if a.OwnerID != nil {
		p.OwnerID = uuid.NullUUID{UUID: *a.OwnerID, Valid: true}
	}
	id, err := q.UpsertAccount(ctx, p)
	if err != nil {
		return 0, err
	}
	fresh[a.Code] = id
	return id, nil
}
