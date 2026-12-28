package orders

import (
	"context"
	"testing"

	"github.com/google/uuid"
)

// #24: the rider waited at the door, called and took a photo (dispatch checks
// those), and orders closes the order with the customer at fault.
func TestUndeliverable(t *testing.T) {
	f := setup(t)
	ctx := context.Background()
	cid, _ := f.customer.UserID()
	o, err := f.svc.Place(ctx, cid, PlaceRequest{Cart: f.cart(), PaymentMethod: "cod", IdempotencyKey: uuid.NewString()})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.svc.Transition(ctx, f.owner, o.ID, Change{To: StatusAccepted, PrepMinutes: 20}); err != nil {
		t.Fatal(err)
	}
	if err := f.svc.AssignRider(ctx, o.ID, f.riderID); err != nil {
		t.Fatal(err)
	}
	// Not picked up yet: refused.
	_, err = f.svc.Undeliverable(ctx, o.ID, f.riderID)
	wantErr(t, err, "invalid_transition")
	trips, _ := f.svc.RiderTrips(ctx, f.riderID)
	if _, err := f.svc.Transition(ctx, f.owner, o.ID, Change{To: StatusPickedUp, OTP: trips[0].PickupOTP}); err != nil {
		t.Fatal(err)
	}
	// Only the rider on the trip.
	_, err = f.svc.Undeliverable(ctx, o.ID, uuid.New())
	wantErr(t, err, "invalid_transition")
	if _, err := f.svc.Undeliverable(ctx, o.ID, f.riderID); err != nil {
		t.Fatal(err)
	}
	v, err := f.svc.Get(ctx, f.customer, o.ID)
	if err != nil || v.Status != StatusCancelled || v.Fault != FaultCustomer || v.RefundPaise != 0 {
		t.Fatalf("closed order: %+v %v", v, err)
	}
	var reason string
	if err := f.svc.pool.QueryRow(ctx, `SELECT cancel_reason FROM orders.orders WHERE id = $1`, o.ID).Scan(&reason); err != nil || reason != ReasonCustomerUnreachable {
		t.Fatalf("reason %q %v", reason, err)
	}
	// A repeat is refused rather than closing twice.
	_, err = f.svc.Undeliverable(ctx, o.ID, f.riderID)
	wantErr(t, err, "invalid_transition")
}
