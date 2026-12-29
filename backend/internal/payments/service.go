package payments

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/url"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/kaushik199501/food-delivery-app/backend/internal/payments/paymentsdb"
)

// Orders is what payments needs from the order service. It is an interface
// so this package doesn't depend on orders (orders depends on it).
type Orders interface {
	// MarkPaid moves an order that waits for payment to placed, inside tx.
	// It returns ErrNotWaiting when the order no longer waits (cancelled,
	// switched to cash, or paid by another attempt).
	MarkPaid(ctx context.Context, tx pgx.Tx, orderID uuid.UUID, amountPaise int64) error
	// TipPaid records an after-delivery tip as paid, inside tx. It returns
	// ErrNotWaiting when the tip was already paid.
	TipPaid(ctx context.Context, tx pgx.Tx, orderID uuid.UUID, amountPaise int64, method string) error
	// PurchasePaid hands over something bought that isn't an order (#40), inside
	// tx. ErrNotWaiting sends the money straight back.
	PurchasePaid(ctx context.Context, tx pgx.Tx, purpose string, id uuid.UUID, amountPaise int64) error
}

// What an online payment is for.
const (
	ForOrder = "order"
	ForTip   = "tip"
	// ForMembership: the payment's order_id holds the membership's id.
	ForMembership = "membership"
	ForGiftCard   = "gift_card"
	// Party orders are paid in up to two parts (#43).
	ForPartyDeposit = "party_deposit"
	ForPartyBalance = "party_balance"
)

// ErrNotWaiting: the order isn't waiting for a payment any more.
var ErrNotWaiting = errors.New("payments: order is not waiting for payment")

// ErrWalletLow: the wallet doesn't hold enough.
var ErrWalletLow = errors.New("payments: wallet balance is too low")

// ErrBadReturn: the app's return address isn't one we send people to.
var ErrBadReturn = errors.New("payments: return address not allowed")

// Refund destinations.
const (
	ToSource = "source"
	ToWallet = "wallet"
)

// Kolkata is the business day for reconciliation.
var Kolkata = time.FixedZone("IST", 5*3600+1800)

// Service runs payments.
type Service struct {
	pool     *pgxpool.Pool
	q        *paymentsdb.Queries
	provider Provider
	orders   Orders
	log      *slog.Logger
	// Where a payment page may send people back to: app link schemes
	// (fdcustomer) and website origins (https://www.example.in).
	returnTo map[string]bool
	kick     chan struct{}
}

// NewService wires payments. returnTo lists app link schemes and website
// origins. Call SetOrders before serving.
func NewService(pool *pgxpool.Pool, p Provider, returnTo []string, log *slog.Logger) *Service {
	s := &Service{pool: pool, q: paymentsdb.New(pool), provider: p, log: log, returnTo: map[string]bool{}, kick: make(chan struct{}, 1)}
	for _, v := range returnTo {
		if v = strings.TrimRight(strings.TrimSpace(v), "/"); v != "" {
			s.returnTo[strings.ToLower(v)] = true
		}
	}
	if sim, ok := p.(*Sim); ok {
		sim.deliver = s.HandleWebhook
	}
	return s
}

// SetOrders completes the wiring (the two services refer to each other).
func (s *Service) SetOrders(o Orders) { s.orders = o }

// Provider is the gateway in use.
func (s *Service) Provider() Provider { return s.provider }

// ---------- paying ----------

func (s *Service) checkReturn(raw string) error {
	if raw == "" {
		return nil
	}
	u, err := url.Parse(raw)
	if err != nil || u.User != nil {
		return ErrBadReturn
	}
	// A web address must match a listed origin exactly; "https" on its own
	// is never enough, or anyone could be sent anywhere.
	key := strings.ToLower(u.Scheme)
	if key == "http" || key == "https" {
		key += "://" + strings.ToLower(u.Host)
	}
	if !s.returnTo[key] {
		return ErrBadReturn
	}
	return nil
}

// Start opens a payment attempt for an order (or a tip on it: purpose ForTip)
// and returns the payment page. Each call is a new attempt, so "try again"
// after a failure just works.
func (s *Service) Start(ctx context.Context, purpose string, orderID, customerID uuid.UUID, amountPaise int64, returnURL string) (Checkout, error) {
	if err := s.checkReturn(returnURL); err != nil {
		return Checkout{}, err
	}
	co, err := s.provider.CreateOrder(ctx, orderID.String(), amountPaise, returnURL)
	if err != nil {
		return Checkout{}, fmt.Errorf("payments: gateway: %w", err)
	}
	if _, err := s.q.CreatePayment(ctx, paymentsdb.CreatePaymentParams{
		OrderID: orderID, CustomerID: customerID, AmountPaise: amountPaise, Provider: s.provider.Name(), ProviderOrderID: co.ProviderOrderID,
		Purpose: purpose,
	}); err != nil {
		return Checkout{}, err
	}
	return co, nil
}

// HandleWebhook verifies and applies a gateway webhook. Safe to repeat.
func (s *Service) HandleWebhook(ctx context.Context, body []byte, signature string) error {
	sim, ok := s.provider.(*Sim)
	if !ok {
		return errors.New("payments: no webhook parser for this gateway")
	}
	ev, err := sim.parse(body, signature)
	if err != nil {
		return err
	}
	return s.apply(ctx, ev)
}

// apply records what the gateway says happened, and on a capture moves the
// order to placed in the same transaction. Money that arrives for an order
// that no longer waits (cancelled, or paid twice) goes straight back.
func (s *Service) apply(ctx context.Context, ev GatewayPayment) error {
	refundQueued := false
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		q := s.q.WithTx(tx)
		p, err := q.GetPaymentByProviderOrder(ctx, ev.ProviderOrderID)
		if errors.Is(err, pgx.ErrNoRows) {
			return fmt.Errorf("payments: unknown gateway order %s", ev.ProviderOrderID)
		}
		if err != nil {
			return err
		}
		switch {
		case p.Status != StatusCreated:
			return nil // already applied
		case ev.Status == StatusFailed:
			return q.FailPayment(ctx, paymentsdb.FailPaymentParams{ID: p.ID, FailureReason: ev.FailureReason})
		case ev.Status != StatusCaptured:
			return nil
		case ev.AmountPaise != p.AmountPaise:
			return fmt.Errorf("payments: %s captured %d, expected %d", ev.ProviderOrderID, ev.AmountPaise, p.AmountPaise)
		}
		at := ev.CapturedAt
		if at.IsZero() {
			at = time.Now()
		}
		if err := q.CapturePayment(ctx, paymentsdb.CapturePaymentParams{
			ID: p.ID, ProviderPaymentID: pgtype.Text{String: ev.ProviderPaymentID, Valid: true}, Method: ev.Method, CapturedAt: &at,
		}); err != nil {
			return err
		}
		switch p.Purpose {
		case ForOrder:
			err = s.orders.MarkPaid(ctx, tx, p.OrderID, p.AmountPaise)
		case ForTip:
			err = s.orders.TipPaid(ctx, tx, p.OrderID, p.AmountPaise, "online")
		default:
			err = s.orders.PurchasePaid(ctx, tx, p.Purpose, p.OrderID, p.AmountPaise)
		}
		if !errors.Is(err, ErrNotWaiting) {
			return err
		}
		s.log.Warn("payments: money arrived for something no longer waiting; refunding", "order", p.OrderID, "for", p.Purpose, "payment", ev.ProviderPaymentID)
		_, err = q.CreateRefund(ctx, paymentsdb.CreateRefundParams{
			OrderID: p.OrderID, Kind: p.Purpose, PaymentID: uuid.NullUUID{UUID: p.ID, Valid: true}, CustomerID: p.CustomerID,
			AmountPaise: p.AmountPaise, Destination: ToSource, Status: "pending", Reason: "paid after the order was closed",
		})
		if errors.Is(err, pgx.ErrNoRows) {
			// The order already has a refund (it was paid and then cancelled);
			// this second payment needs a person: leave it for reconciliation.
			s.log.Error("payments: second payment for a refunded order needs a manual refund", "order", p.OrderID)
			return nil
		}
		refundQueued = err == nil
		return err
	})
	if refundQueued {
		s.Kick()
	}
	return err
}

// Check asks the gateway about every unsettled attempt of an order and
// applies the answers: for when the customer returns before the webhook.
func (s *Service) Check(ctx context.Context, orderIDs ...uuid.UUID) error {
	open, err := s.q.OpenAttemptsForOrders(ctx, orderIDs)
	if err != nil {
		return err
	}
	for _, p := range open {
		g, err := s.provider.Lookup(ctx, p.ProviderOrderID)
		if err != nil {
			return err
		}
		if g.Status != StatusCreated {
			if err := s.apply(ctx, g); err != nil {
				return err
			}
		}
	}
	return nil
}

// ---------- the wallet ----------

// moveWallet changes a wallet inside tx and writes the history line.
// It returns false when the line already exists (a repeat).
func moveWallet(ctx context.Context, q *paymentsdb.Queries, customerID uuid.UUID, amount int64, kind string, orderID uuid.UUID, note string) (bool, error) {
	w, err := q.LockWallet(ctx, customerID)
	if err != nil {
		return false, err
	}
	bal := w.BalancePaise + amount
	if bal < 0 {
		return false, ErrWalletLow
	}
	if _, err := q.InsertWalletTxn(ctx, paymentsdb.InsertWalletTxnParams{
		CustomerID: customerID, AmountPaise: amount, Kind: kind, OrderID: uuid.NullUUID{UUID: orderID, Valid: orderID != uuid.Nil},
		Note: note, BalanceAfterPaise: bal,
	}); errors.Is(err, pgx.ErrNoRows) {
		return false, nil
	} else if err != nil {
		return false, err
	}
	return true, q.SetWalletBalance(ctx, paymentsdb.SetWalletBalanceParams{CustomerID: customerID, BalancePaise: bal})
}

// PayFromWallet takes an order's total from the wallet, inside the order's
// transaction.
func (s *Service) PayFromWallet(ctx context.Context, tx pgx.Tx, customerID, orderID uuid.UUID, amountPaise int64, code string) error {
	_, err := moveWallet(ctx, s.q.WithTx(tx), customerID, -amountPaise, "order_payment", orderID, "Order "+code)
	return err
}

// TipFromWallet takes an after-delivery tip from the wallet, inside tx.
func (s *Service) TipFromWallet(ctx context.Context, tx pgx.Tx, customerID, orderID uuid.UUID, amountPaise int64, code string) error {
	_, err := moveWallet(ctx, s.q.WithTx(tx), customerID, -amountPaise, "tip", orderID, "Tip for order "+code)
	return err
}

// BuyFromWallet pays for something that isn't an order from the wallet, inside
// tx. The purpose is also the kind of the wallet line, and id makes it once only.
func (s *Service) BuyFromWallet(ctx context.Context, tx pgx.Tx, customerID uuid.UUID, purpose string, id uuid.UUID, amountPaise int64, note string) error {
	_, err := moveWallet(ctx, s.q.WithTx(tx), customerID, -amountPaise, purpose, id, note)
	return err
}

// RefundPurchase gives back what was paid for something that isn't an order,
// inside tx: to the wallet at once, or to the source through the gateway.
// It returns where the money goes; call Kick after the transaction.
func (s *Service) RefundPurchase(ctx context.Context, tx pgx.Tx, purpose string, id, customerID uuid.UUID, amountPaise int64, method, destination, note string) (string, error) {
	q := s.q.WithTx(tx)
	r := paymentsdb.CreateRefundParams{OrderID: id, Kind: purpose, CustomerID: customerID, AmountPaise: amountPaise,
		Destination: ToWallet, Status: "processed", Reason: note}
	if method == "online" && destination != ToWallet {
		p, err := q.CapturedPaymentFor(ctx, paymentsdb.CapturedPaymentForParams{OrderID: id, Purpose: purpose})
		if err != nil {
			return "", err
		}
		r.PaymentID, r.Destination, r.Status = uuid.NullUUID{UUID: p.ID, Valid: true}, ToSource, "pending"
	} else {
		now := time.Now()
		r.ProcessedAt = &now
		if _, err := moveWallet(ctx, q, customerID, amountPaise, purpose+"_refund", id, note); err != nil {
			return "", err
		}
	}
	_, err := q.CreateRefund(ctx, r)
	return r.Destination, err
}

// Credit adds money to a wallet for something that isn't a refund (an invite
// or a gift card), inside tx. kind and id make it once only.
func (s *Service) Credit(ctx context.Context, tx pgx.Tx, customerID uuid.UUID, kind string, id uuid.UUID, amountPaise int64, note string) error {
	_, err := moveWallet(ctx, s.q.WithTx(tx), customerID, amountPaise, kind, id, note)
	return err
}

// Forfeit writes off the wallet of a customer who deleted their account and
// gave up the balance (#31); the ledger books the same amount. Inside tx.
func (s *Service) Forfeit(ctx context.Context, tx pgx.Tx, customerID uuid.UUID) error {
	q := s.q.WithTx(tx)
	w, err := q.GetWallet(ctx, customerID)
	if errors.Is(err, pgx.ErrNoRows) || (err == nil && w.BalancePaise == 0) {
		return nil
	}
	if err != nil {
		return err
	}
	_, err = moveWallet(ctx, q, customerID, -w.BalancePaise, "forfeit", uuid.Nil, "Given up when the account was deleted")
	return err
}

// WalletTxn is one line of wallet history.
type WalletTxn struct {
	ID           int64      `json:"id"`
	AmountPaise  int64      `json:"amount_paise"`
	Kind         string     `json:"kind"`
	OrderID      *uuid.UUID `json:"order_id,omitempty"`
	Note         string     `json:"note"`
	BalancePaise int64      `json:"balance_after_paise"`
	At           time.Time  `json:"at"`
}

// Wallet is a customer's balance and recent history.
type Wallet struct {
	BalancePaise int64       `json:"balance_paise"`
	Txns         []WalletTxn `json:"txns"`
}

// Balance is a customer's wallet balance (0 when they have none).
func (s *Service) Balance(ctx context.Context, customerID uuid.UUID) (int64, error) {
	w, err := s.q.GetWallet(ctx, customerID)
	if errors.Is(err, pgx.ErrNoRows) {
		return 0, nil
	}
	return w.BalancePaise, err
}

// Wallet returns the balance and 30 history lines older than beforeID (0 = newest).
func (s *Service) Wallet(ctx context.Context, customerID uuid.UUID, beforeID int64) (Wallet, error) {
	bal, err := s.Balance(ctx, customerID)
	if err != nil {
		return Wallet{}, err
	}
	rows, err := s.q.ListWalletTxns(ctx, paymentsdb.ListWalletTxnsParams{CustomerID: customerID, BeforeID: pgtype.Int8{Int64: beforeID, Valid: beforeID > 0}})
	if err != nil {
		return Wallet{}, err
	}
	out := Wallet{BalancePaise: bal, Txns: make([]WalletTxn, len(rows))}
	for i, r := range rows {
		t := WalletTxn{ID: r.ID, AmountPaise: r.AmountPaise, Kind: r.Kind, Note: r.Note, BalancePaise: r.BalanceAfterPaise, At: r.CreatedAt}
		if r.OrderID.Valid {
			id := r.OrderID.UUID
			t.OrderID = &id
		}
		out.Txns[i] = t
	}
	return out, nil
}

// ---------- refunds ----------

// RefundRequest is money back on an order: the order's own refund (a cancel)
// or, with Support set, one from a complaint after delivery.
type RefundRequest struct {
	Support     bool
	OrderID     uuid.UUID
	CustomerID  uuid.UUID
	Code        string
	AmountPaise int64
	Method      string // the order's payment method: online or wallet
	Destination string // source or wallet; wallet-paid orders always go back to the wallet
	Reason      string
}

// Refund records a refund inside the order's transaction. Wallet refunds
// are done at once; refunds to source are sent to the gateway right after
// the transaction (and retried until they go through). It returns where the
// money goes.
func (s *Service) Refund(ctx context.Context, tx pgx.Tx, r RefundRequest) (string, error) {
	q := s.q.WithTx(tx)
	dest := ToSource
	if r.Method == "wallet" || r.Destination == ToWallet {
		dest = ToWallet
	}
	kind, walletKind, note := "order", "refund", "Refund for order "+r.Code
	if r.Support {
		kind, walletKind, note = "support", "support_refund", "Refund for a problem with order "+r.Code
	}
	if r.Method == "cod" {
		dest = ToWallet // nothing to send back to: cash was paid at the door
	}
	params := paymentsdb.CreateRefundParams{
		OrderID: r.OrderID, Kind: kind, CustomerID: r.CustomerID, AmountPaise: r.AmountPaise, Destination: dest, Status: "pending", Reason: r.Reason,
	}
	if dest == ToSource {
		p, err := q.CapturedPaymentForOrder(ctx, r.OrderID)
		if errors.Is(err, pgx.ErrNoRows) {
			// Paid but no gateway payment on record (an order from before
			// payments existed): the wallet is the only way back.
			dest, params.Destination = ToWallet, ToWallet
		} else if err != nil {
			return "", err
		} else {
			params.PaymentID = uuid.NullUUID{UUID: p.ID, Valid: true}
		}
	}
	if dest == ToWallet {
		now := time.Now()
		params.Status, params.ProcessedAt = "processed", &now
		if _, err := moveWallet(ctx, q, r.CustomerID, r.AmountPaise, walletKind, r.OrderID, note); err != nil {
			return "", err
		}
	}
	if _, err := q.CreateRefund(ctx, params); err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return "", err
	}
	return dest, nil
}

// Kick asks the background loop to send pending refunds now.
func (s *Service) Kick() {
	select {
	case s.kick <- struct{}{}:
	default:
	}
}

// SendRefunds sends pending refunds to the gateway. Each is claimed with
// SKIP LOCKED in its own transaction, so several servers can run this.
func (s *Service) SendRefunds(ctx context.Context) (int, error) {
	pending, err := s.q.ClaimPendingRefunds(ctx)
	if err != nil {
		return 0, err
	}
	done := 0
	for _, r := range pending {
		err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
			q := s.q.WithTx(tx)
			if _, err := q.GetRefundForUpdate(ctx, r.ID); err != nil {
				return err // another server has it
			}
			var payID string
			if r.PaymentID.Valid {
				p, err := q.GetPayment(ctx, r.PaymentID.UUID)
				if err != nil {
					return err
				}
				payID = p.ProviderPaymentID.String
			}
			ref, err := s.provider.Refund(ctx, payID, r.AmountPaise, r.ID.String())
			if err != nil {
				s.log.Warn("payments: refund failed; will retry", "refund", r.ID, "err", err)
				return q.RefundAttemptFailed(ctx, paymentsdb.RefundAttemptFailedParams{ID: r.ID, LastError: err.Error()})
			}
			done++
			return q.RefundProcessed(ctx, paymentsdb.RefundProcessedParams{ID: r.ID, ProviderRefundID: pgtype.Text{String: ref, Valid: true}})
		})
		if err != nil && !errors.Is(err, pgx.ErrNoRows) {
			return done, err
		}
	}
	return done, nil
}

// Run sends refunds (at once when kicked, else every 30 s) and runs the
// daily reconciliation for yesterday after 02:00 Kolkata time.
func (s *Service) Run(ctx context.Context) {
	tick := time.NewTicker(30 * time.Second)
	defer tick.Stop()
	for {
		if _, err := s.SendRefunds(ctx); err != nil && ctx.Err() == nil {
			s.log.Warn("payments: refund loop", "err", err)
		}
		if err := s.dailyRecon(ctx, time.Now()); err != nil && ctx.Err() == nil {
			s.log.Warn("payments: reconciliation", "err", err)
		}
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		case <-s.kick:
		}
	}
}
