package ledger

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/kaushik199501/food-delivery-app/backend/internal/ledger/ledgerdb"
)

// Error is a failure the client can act on.
type Error struct {
	Status  int
	Code    string
	Message string
}

func (e *Error) Error() string { return e.Code + ": " + e.Message }

var errNotFound = &Error{http.StatusNotFound, "not_found", "no such account"}

// Balance is one account with its balance in the account's natural sign:
// what we hold for assets, what we owe for liabilities.
type Balance struct {
	ID           int64      `json:"id"`
	Code         string     `json:"code"`
	Kind         string     `json:"kind"`
	Name         string     `json:"name"`
	OwnerType    string     `json:"owner_type,omitempty"`
	OwnerID      *uuid.UUID `json:"owner_id,omitempty"`
	BalancePaise int64      `json:"balance_paise"`
}

func natural(kind string, debitMinusCredit int64) int64 {
	if kind == "asset" || kind == "expense" {
		return debitMinusCredit
	}
	return -debitMinusCredit
}

// OwnerBalances lists a restaurant's or rider's accounts.
func (s *Service) OwnerBalances(ctx context.Context, ownerType string, ownerID uuid.UUID) ([]Balance, error) {
	rows, err := s.q.ListOwnerBalances(ctx, ledgerdb.ListOwnerBalancesParams{OwnerType: ownerType, OwnerID: uuid.NullUUID{UUID: ownerID, Valid: true}})
	if err != nil {
		return nil, err
	}
	out := make([]Balance, len(rows))
	for i, r := range rows {
		out[i] = Balance{ID: r.ID, Code: r.Code, Kind: r.Kind, Name: r.Name, BalancePaise: natural(r.Kind, r.DebitMinusCreditPaise)}
	}
	return out, nil
}

// RiderSummary is the rider's money screen.
type RiderSummary struct {
	// What we owe the rider: trip pay and tips not yet paid out.
	EarnedPaise int64 `json:"earned_paise"`
	// COD cash the rider holds that belongs to us.
	CashInHandPaise int64 `json:"cash_in_hand_paise"`
	// Pay taken in advance and not paid back yet (#52).
	AdvancePaise int64 `json:"advance_paise"`
	// Earned minus cash and advance: positive means we pay the rider, negative means the
	// rider deposits cash.
	NetPaise int64 `json:"net_paise"`
}

// Rider sums a rider's accounts.
func (s *Service) Rider(ctx context.Context, riderID uuid.UUID) (*RiderSummary, error) {
	return riderSummary(ctx, s.q, riderID)
}

func riderSummary(ctx context.Context, q *ledgerdb.Queries, riderID uuid.UUID) (*RiderSummary, error) {
	bs, err := q.ListOwnerBalances(ctx, ledgerdb.ListOwnerBalancesParams{OwnerType: "rider", OwnerID: uuid.NullUUID{UUID: riderID, Valid: true}})
	if err != nil {
		return nil, err
	}
	var out RiderSummary
	for _, b := range bs {
		switch b.Code {
		case accRiderPayable(riderID).Code:
			out.EarnedPaise = -b.DebitMinusCreditPaise
		case accRiderCash(riderID).Code:
			out.CashInHandPaise = b.DebitMinusCreditPaise
		case accRiderAdvance(riderID).Code:
			out.AdvancePaise = b.DebitMinusCreditPaise
		}
	}
	out.NetPaise = out.EarnedPaise - out.CashInHandPaise - out.AdvancePaise
	return &out, nil
}

// RestaurantSummary is what the restaurant is owed.
type RestaurantSummary struct {
	PayablePaise int64 `json:"payable_paise"`
}

// Restaurant returns the amount owed to a restaurant.
func (s *Service) Restaurant(ctx context.Context, restaurantID uuid.UUID) (*RestaurantSummary, error) {
	bs, err := s.OwnerBalances(ctx, "restaurant", restaurantID)
	if err != nil {
		return nil, err
	}
	var out RestaurantSummary
	for _, b := range bs {
		if b.Code == accRestaurant(restaurantID).Code {
			out.PayablePaise = b.BalancePaise
		}
	}
	return &out, nil
}

// AllBalances lists every account (admin), up to 500.
func (s *Service) AllBalances(ctx context.Context) ([]Balance, error) {
	rows, err := s.q.ListAllBalances(ctx, 500)
	if err != nil {
		return nil, err
	}
	out := make([]Balance, len(rows))
	for i, r := range rows {
		b := Balance{ID: r.ID, Code: r.Code, Kind: r.Kind, Name: r.Name, OwnerType: r.OwnerType, BalancePaise: natural(r.Kind, r.DebitMinusCreditPaise)}
		if r.OwnerID.Valid {
			id := r.OwnerID.UUID
			b.OwnerID = &id
		}
		out[i] = b
	}
	return out, nil
}

// EntryLine is one posting in an order's entries (positive = debit).
type EntryLine struct {
	EntryID     int64     `json:"entry_id"`
	EntryKind   string    `json:"entry_kind"`
	Memo        string    `json:"memo"`
	At          time.Time `json:"at"`
	AccountCode string    `json:"account_code"`
	AccountName string    `json:"account_name"`
	AmountPaise int64     `json:"amount_paise"`
}

// OrderEntries lists every posting booked for an order (admin).
func (s *Service) OrderEntries(ctx context.Context, orderID uuid.UUID) ([]EntryLine, error) {
	rows, err := s.q.ListOrderPostings(ctx, uuid.NullUUID{UUID: orderID, Valid: true})
	if err != nil {
		return nil, err
	}
	out := make([]EntryLine, len(rows))
	for i, r := range rows {
		out[i] = EntryLine{EntryID: r.EntryID, EntryKind: r.EntryKind, Memo: r.Memo, At: r.CreatedAt, AccountCode: r.Code, AccountName: r.Name, AmountPaise: r.AmountPaise}
	}
	return out, nil
}

// Statement is one page of an account's postings, newest first.
type Statement struct {
	Account  Balance         `json:"account"`
	Postings []StatementLine `json:"postings"`
}

// StatementLine is one posting on an account.
type StatementLine struct {
	ID          int64      `json:"id"`
	AmountPaise int64      `json:"amount_paise"`
	At          time.Time  `json:"at"`
	EntryKind   string     `json:"entry_kind"`
	OrderID     *uuid.UUID `json:"order_id,omitempty"`
	Memo        string     `json:"memo"`
}

// AccountStatement returns an account's postings before a posting id (admin).
func (s *Service) AccountStatement(ctx context.Context, accountID int64, beforeID *int64) (*Statement, error) {
	a, err := s.q.GetAccountByID(ctx, accountID)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, errNotFound
	}
	if err != nil {
		return nil, err
	}
	p := ledgerdb.ListAccountPostingsParams{AccountID: accountID}
	if beforeID != nil {
		p.BeforeID = pgtype.Int8{Int64: *beforeID, Valid: true}
	}
	rows, err := s.q.ListAccountPostings(ctx, p)
	if err != nil {
		return nil, err
	}
	st := &Statement{Account: Balance{ID: a.ID, Code: a.Code, Kind: a.Kind, Name: a.Name, OwnerType: a.OwnerType}, Postings: make([]StatementLine, len(rows))}
	for i, r := range rows {
		l := StatementLine{ID: r.ID, AmountPaise: r.AmountPaise, At: r.CreatedAt, EntryKind: r.EntryKind, Memo: r.Memo}
		if r.OrderID.Valid {
			id := r.OrderID.UUID
			l.OrderID = &id
		}
		st.Postings[i] = l
	}
	return st, nil
}

// TrialBalance sums every posting ever made. Anything but zero is a bug.
func (s *Service) TrialBalance(ctx context.Context) (int64, error) {
	return s.q.TrialBalance(ctx)
}

// RejectedEvent is an order event the ledger couldn't book.
type RejectedEvent struct {
	ID      int64           `json:"id"`
	Topic   string          `json:"topic"`
	OrderID *uuid.UUID      `json:"order_id,omitempty"`
	Reason  string          `json:"reason"`
	Payload json.RawMessage `json:"payload"`
	At      time.Time       `json:"at"`
}

// Rejected lists the latest 100 rejected events (admin).
func (s *Service) Rejected(ctx context.Context) ([]RejectedEvent, error) {
	rows, err := s.q.ListRejectedEvents(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]RejectedEvent, len(rows))
	for i, r := range rows {
		ev := RejectedEvent{ID: r.ID, Topic: r.Topic, Reason: r.Reason, Payload: r.Payload, At: r.CreatedAt}
		if r.OrderID.Valid {
			id := r.OrderID.UUID
			ev.OrderID = &id
		}
		out[i] = ev
	}
	return out, nil
}
