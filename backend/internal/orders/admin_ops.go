package orders

import (
	"context"
	"errors"
	"net/http"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/kaushik199501/food-delivery-app/backend/internal/orders/ordersdb"
)

var errAlreadyHandled = newErr(http.StatusConflict, "already_handled", "this order's complaint is already decided; see it in the Support desk")

// AdminRefund gives money back on a delivered order without waiting for the
// customer to complain (#30), e.g. after they phoned. It goes through the
// same complaint record as the Support desk, so the ledger, the restaurant
// charge and the customer's notification work the same way. An open
// complaint on the order is decided; a decided one can't be refunded again.
func (s *Service) AdminRefund(ctx context.Context, agent, orderID uuid.UUID, d Decision) (*Ticket, error) {
	t, err := s.q.GetTicketForOrder(ctx, orderID)
	switch {
	case err == nil && t.Status != "open":
		return nil, errAlreadyHandled
	case err == nil:
		return s.DecideTicket(ctx, agent, t.ID, d)
	case !errors.Is(err, pgx.ErrNoRows):
		return nil, err
	}
	o, err := s.q.GetOrder(ctx, orderID)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, errNotFound
	}
	if err != nil {
		return nil, err
	}
	if o.Status != StatusDelivered {
		return nil, newErr(http.StatusConflict, "not_delivered", "only delivered orders can be refunded here; cancel an open order instead")
	}
	t, err = s.q.CreateTicket(ctx, ordersdb.CreateTicketParams{
		OrderID: orderID, OrderCode: o.Code, CustomerID: o.CustomerID, RestaurantID: o.RestaurantID, RiderID: o.RiderID,
		Issue: IssueOther, Items: []byte("[]"), Note: "Opened by our team.", Photos: []string{}, EscalatedReason: "opened by staff",
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return s.AdminRefund(ctx, agent, orderID, d) // the customer reported it a moment ago
	}
	if err != nil {
		return nil, err
	}
	return s.DecideTicket(ctx, agent, t.ID, d)
}
