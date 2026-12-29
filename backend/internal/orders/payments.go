package orders

import (
	"context"
	"errors"
	"net/http"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/kaushik199501/food-delivery-app/backend/internal/orders/ordersdb"
	"github.com/kaushik199501/food-delivery-app/backend/internal/payments"
)

// PaymentWindow is how long an online order waits for its payment.
const PaymentWindow = 15 * time.Minute

var _ payments.Orders = (*Service)(nil)

// MarkPaid places an order whose payment arrived (called by payments inside
// its transaction). The restaurant hears about the order only now.
func (s *Service) MarkPaid(ctx context.Context, tx pgx.Tx, orderID uuid.UUID, amountPaise int64) error {
	q := s.q.WithTx(tx)
	o, err := q.GetOrderForUpdate(ctx, orderID)
	if err != nil {
		return err
	}
	if o.Status != StatusAwaitingPayment {
		return payments.ErrNotWaiting
	}
	if o.TotalPaise != amountPaise {
		return errors.New("orders: paid amount differs from the order total")
	}
	to := firstStatus(o.ReleaseAt)
	if err := q.UpdateOrderStatus(ctx, ordersdb.UpdateOrderStatusParams{
		ID: orderID, Status: to, PaymentStatus: pgtype.Text{String: "paid", Valid: true},
	}); err != nil {
		return err
	}
	if err := q.InsertStatusEvent(ctx, ordersdb.InsertStatusEventParams{
		OrderID: orderID, FromStatus: pgtype.Text{String: o.Status, Valid: true}, ToStatus: to,
		ActorRole: ActorSystem, Note: "payment received",
	}); err != nil {
		return err
	}
	updated, err := q.GetOrder(ctx, orderID)
	if err != nil {
		return err
	}
	return announce(ctx, q, updated)
}

// awaiting loads a customer's own order that waits for payment.
func (s *Service) awaiting(ctx context.Context, customerID, orderID uuid.UUID) (ordersdb.OrdersOrder, error) {
	o, err := s.q.GetOrder(ctx, orderID)
	if errors.Is(err, pgx.ErrNoRows) || err == nil && o.CustomerID != customerID {
		return o, errNotFound
	}
	if err != nil {
		return o, err
	}
	if o.Status != StatusAwaitingPayment {
		return o, errNotAwaiting
	}
	return o, nil
}

// PayLink is where the app sends the customer to pay.
type PayLink struct {
	CheckoutURL string    `json:"checkout_url"`
	ExpiresAt   time.Time `json:"expires_at"`
}

// Pay opens a payment for an order waiting for one. Calling it again (after
// a failed or abandoned attempt) opens a fresh one.
func (s *Service) Pay(ctx context.Context, customerID, orderID uuid.UUID, returnURL string) (*PayLink, error) {
	o, err := s.awaiting(ctx, customerID, orderID)
	if err != nil {
		return nil, err
	}
	if o.PaymentExpiresAt != nil && time.Now().After(*o.PaymentExpiresAt) {
		return nil, newErr(http.StatusConflict, "payment_expired", "the time to pay for this order is over; please order again")
	}
	co, err := s.pay.Start(ctx, payments.ForOrder, orderID, customerID, o.TotalPaise, returnURL)
	if errors.Is(err, payments.ErrBadReturn) {
		return nil, invalid("return_url is not an app link we can send people back to")
	}
	if err != nil {
		return nil, err
	}
	link := &PayLink{CheckoutURL: co.URL}
	if o.PaymentExpiresAt != nil {
		link.ExpiresAt = *o.PaymentExpiresAt
	}
	return link, nil
}

// CheckPayment asks the gateway about the order's payment (for when the
// customer comes back before the gateway's webhook) and returns the order.
func (s *Service) CheckPayment(ctx context.Context, customerID, orderID uuid.UUID) (*OrderView, error) {
	o, err := s.q.GetOrder(ctx, orderID)
	if errors.Is(err, pgx.ErrNoRows) || err == nil && o.CustomerID != customerID {
		return nil, errNotFound
	}
	if err != nil {
		return nil, err
	}
	if o.Status == StatusAwaitingPayment {
		if err := s.pay.Check(ctx, orderID); err != nil {
			return nil, err
		}
	}
	return s.view(ctx, orderID, ActorCustomer)
}

// PayCash turns an order waiting for an online payment into cash on
// delivery, for a customer whose payment keeps failing.
func (s *Service) PayCash(ctx context.Context, customerID, orderID uuid.UUID) (*OrderView, error) {
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		q := s.q.WithTx(tx)
		o, err := q.GetOrderForUpdate(ctx, orderID)
		if errors.Is(err, pgx.ErrNoRows) || err == nil && o.CustomerID != customerID {
			return errNotFound
		}
		if err != nil {
			return err
		}
		if o.Status != StatusAwaitingPayment {
			return errNotAwaiting
		}
		if o.Fulfilment == Pickup {
			return errPrepayPickup
		}
		if o.HideBill {
			return errPrepayHidden
		}
		to := firstStatus(o.ReleaseAt)
		if err := q.SwitchToCash(ctx, ordersdb.SwitchToCashParams{ID: orderID, Status: to}); err != nil {
			return err
		}
		if err := q.InsertStatusEvent(ctx, ordersdb.InsertStatusEventParams{
			OrderID: orderID, FromStatus: pgtype.Text{String: o.Status, Valid: true}, ToStatus: to,
			ActorRole: ActorCustomer, ActorID: uuid.NullUUID{UUID: customerID, Valid: true}, Note: "switched to cash on delivery",
		}); err != nil {
			return err
		}
		updated, err := q.GetOrder(ctx, orderID)
		if err != nil {
			return err
		}
		return announce(ctx, q, updated)
	})
	if err != nil {
		return nil, err
	}
	return s.view(ctx, orderID, ActorCustomer)
}

// ExpireUnpaid cancels online orders whose payment didn't arrive in time.
// It asks the gateway first, so a payment whose webhook was lost still
// places its order. Returns how many were cancelled.
func (s *Service) ExpireUnpaid(ctx context.Context) (int, error) {
	ids, err := s.q.ListPaymentExpired(ctx)
	if err != nil || len(ids) == 0 {
		return 0, err
	}
	if err := s.pay.Check(ctx, ids...); err != nil {
		s.log.Warn("orders: gateway check before expiry failed", "err", err)
	}
	n := 0
	for _, id := range ids {
		err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
			q := s.q.WithTx(tx)
			o, err := q.GetOrderForUpdate(ctx, id)
			if err != nil {
				return err
			}
			if o.Status != StatusAwaitingPayment {
				return nil // paid after all
			}
			reason := "payment not completed in time"
			if err := q.UpdateOrderStatus(ctx, ordersdb.UpdateOrderStatusParams{
				ID: id, Status: StatusCancelled, CancelReason: pgtype.Text{String: reason, Valid: true},
				Fault: pgtype.Text{String: FaultCustomer, Valid: true},
			}); err != nil {
				return err
			}
			if err := q.InsertStatusEvent(ctx, ordersdb.InsertStatusEventParams{
				OrderID: id, FromStatus: pgtype.Text{String: o.Status, Valid: true}, ToStatus: StatusCancelled,
				ActorRole: ActorSystem, Note: reason,
			}); err != nil {
				return err
			}
			updated, err := q.GetOrder(ctx, id)
			if err != nil {
				return err
			}
			n++
			return outbox(ctx, q, TopicOrderStatusChanged, updated)
		})
		if err != nil {
			return n, err
		}
	}
	return n, nil
}

// RunPaymentExpiry calls ExpireUnpaid every 20 seconds until ctx ends.
func (s *Service) RunPaymentExpiry(ctx context.Context) {
	tick := time.NewTicker(20 * time.Second)
	defer tick.Stop()
	for {
		if _, err := s.ExpireUnpaid(ctx); err != nil && ctx.Err() == nil {
			s.log.Warn("orders: payment expiry", "err", err)
		}
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
	}
}
