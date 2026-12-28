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
//	customer:{id}:prepaid   liability  paid online, not yet delivered
//	customer:{id}:wallet    liability  wallet balance (refunds in, wallet payments out)
//	restaurant:{id}:payable liability  owed to the restaurant
//	rider:{id}:payable      liability  owed to the rider (trip pay and tips)
//	rider:{id}:cash         asset      COD cash the rider collected for us
//
// Payouts to restaurants and riders, and cash deposits, are settlement
// entries (#24).
package ledger

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"sync"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/kaushik199501/food-delivery-app/backend/internal/ledger/ledgerdb"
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
)

// Rules hold the commission terms. Launch defaults; per-restaurant
// contracts replace them (#18).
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

	accounts sync.Map // code -> account id; accounts never change once created
}

// NewService wires the ledger.
func NewService(pool *pgxpool.Pool, trips Trips, rules Rules, log *slog.Logger) *Service {
	return &Service{pool: pool, q: ledgerdb.New(pool), trips: trips, rules: rules, log: log}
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
	posted := false
	fresh := map[string]int64{}
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		qtx := s.q.WithTx(tx)
		entryID, err := qtx.CreateEntry(ctx, ledgerdb.CreateEntryParams{Kind: kind, OrderID: uuid.NullUUID{UUID: orderID, Valid: true}, Memo: memo})
		if errors.Is(err, pgx.ErrNoRows) {
			return nil
		}
		if err != nil {
			return err
		}
		rows := make([]ledgerdb.InsertPostingsParams, len(kept))
		for i, l := range kept {
			id, err := s.accountID(ctx, qtx, l.Account, fresh)
			if err != nil {
				return err
			}
			rows[i] = ledgerdb.InsertPostingsParams{EntryID: entryID, AccountID: id, AmountPaise: l.Paise}
		}
		if _, err := qtx.InsertPostings(ctx, rows); err != nil {
			return err
		}
		posted = true
		return nil
	})
	if err == nil {
		// Only cache ids from a committed transaction.
		for code, id := range fresh {
			s.accounts.Store(code, id)
		}
	}
	return posted, err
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
