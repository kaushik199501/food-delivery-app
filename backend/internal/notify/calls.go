package notify

import (
	"context"
	"crypto/sha256"
	"encoding/binary"
	"errors"
	"fmt"
	"net/http"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/kaushik199501/food-delivery-app/backend/internal/notify/notifydb"
)

// MaskedCall is how to reach the other side without seeing their number:
// dial Number, then type PIN. Simulated until a calling provider (Exotel,
// Knowlarity) is chosen; the call is logged either way.
type MaskedCall struct {
	Number string    `json:"number"`
	PIN    string    `json:"pin"`
	Callee string    `json:"callee"`
	Until  time.Time `json:"until"`
}

var (
	errNoCall   = &Error{http.StatusConflict, "call_unavailable", "calls are open while a rider is on the order"}
	errCallsOff = &Error{http.StatusConflict, "calls_off", "calls aren't set up yet; send a chat message instead"}
)

// StartCall connects a customer with their rider or the rider with the customer.
// Without NOTIFY_MASKED_NUMBER there is no line to dial, so calls are off
// (never fall back to a made-up number: it may belong to someone).
func (s *Service) StartCall(ctx context.Context, c Caller, orderID uuid.UUID) (*MaskedCall, error) {
	if s.cfg.MaskedNumber == "" {
		return nil, errCallsOff
	}
	o, err := s.q.GetOrder(ctx, orderID)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, errNotFound
	}
	if err != nil {
		return nil, err
	}
	var role, callee string
	switch {
	case c.ID == o.CustomerID:
		role, callee = "customer", "rider"
	case c.IsRider && o.RiderID.Valid && o.RiderID.UUID == c.ID:
		role, callee = "rider", "customer"
	default:
		return nil, errNotFound
	}
	final := o.Status == "delivered" || o.Status == "cancelled" || o.Status == "rejected"
	if !o.RiderID.Valid || (final && s.now().Sub(o.UpdatedAt) > 30*time.Minute) {
		return nil, errNoCall
	}
	if err := s.q.InsertCall(ctx, notifydb.InsertCallParams{OrderID: orderID, CallerID: c.ID, CallerRole: role, CalleeRole: callee}); err != nil {
		return nil, err
	}
	sum := sha256.Sum256([]byte(orderID.String() + "|" + role))
	pin := fmt.Sprintf("%04d", binary.BigEndian.Uint32(sum[:4])%10000)
	return &MaskedCall{Number: s.cfg.MaskedNumber, PIN: pin, Callee: callee, Until: s.now().Add(2 * time.Hour)}, nil
}
