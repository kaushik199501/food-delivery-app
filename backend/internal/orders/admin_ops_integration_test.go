package orders

import (
	"context"
	"testing"

	"github.com/google/uuid"

	"github.com/kaushik199501/food-delivery-app/backend/internal/platform/auth"
	"github.com/kaushik199501/food-delivery-app/backend/internal/platform/blob"
)

func TestAdminRefundAndUnassign(t *testing.T) {
	f := setup(t)
	f.svc.SetBlobs(blob.Disk{Dir: t.TempDir()})
	ctx := context.Background()
	admin := claims("admin", auth.Role{Name: auth.RoleStaffSupport})
	agent, _ := admin.UserID()
	cid, _ := f.customer.UserID()

	// Refund on a delivered COD order (paid at the door).
	o := f.delivered(t, ctx)
	tk, err := f.svc.AdminRefund(ctx, agent, o.ID, Decision{RefundPaise: 5000, RefundTo: "wallet", Fault: "restaurant", Note: "Sorry the food was cold."})
	if err != nil || tk.Status != "resolved" || tk.RefundPaise != 5000 || tk.RefundTo != "wallet" || tk.RestaurantChargePaise == 0 {
		t.Fatalf("refund: %+v %v", tk, err)
	}
	if bal, _ := f.svc.pay.Balance(ctx, cid); bal != 5000 {
		t.Fatalf("wallet %d", bal)
	}
	_, err = f.svc.AdminRefund(ctx, agent, o.ID, Decision{RefundPaise: 100, RefundTo: "wallet", Fault: "platform", Note: "More."})
	wantErr(t, err, "already_handled")

	// An open complaint on another order is decided instead of a second record.
	o2 := f.delivered(t, ctx)
	if _, err := f.svc.OpenTicket(ctx, cid, o2.ID, TicketInput{Issue: IssueQuality, Note: "Cold", Items: []claimedLine{{LineNo: 1, Quantity: 1}}}, [][]byte{testPhoto(t)}); err != nil {
		t.Fatal(err)
	}
	tk2, err := f.svc.AdminRefund(ctx, agent, o2.ID, Decision{RefundPaise: 2000, RefundTo: "wallet", Fault: "rider", Note: "Refunded."})
	if err != nil || tk2.Issue != IssueQuality || tk2.RefundPaise != 2000 {
		t.Fatalf("open ticket: %+v %v", tk2, err)
	}
	_, err = f.svc.AdminRefund(ctx, agent, o2.ID, Decision{RefundPaise: 999999, RefundTo: "wallet", Fault: "rider", Note: "x"})
	wantErr(t, err, "already_handled")

	// Not delivered yet: cancel instead.
	open, err := f.svc.Place(ctx, cid, PlaceRequest{Cart: f.cart(), PaymentMethod: "cod", IdempotencyKey: uuid.NewString()})
	if err != nil {
		t.Fatal(err)
	}
	_, err = f.svc.AdminRefund(ctx, agent, open.ID, Decision{RefundPaise: 100, RefundTo: "wallet", Fault: "platform", Note: "x"})
	wantErr(t, err, "not_delivered")

	// Unassign: only the order's rider, only before pickup.
	if _, err := f.svc.Transition(ctx, f.owner, open.ID, Change{To: StatusAccepted, PrepMinutes: 15}); err != nil {
		t.Fatal(err)
	}
	if err := f.svc.AssignRider(ctx, open.ID, f.riderID); err != nil {
		t.Fatal(err)
	}
	wantErr(t, f.svc.UnassignRider(ctx, open.ID, uuid.New(), ""), "invalid_transition")
	if err := f.svc.UnassignRider(ctx, open.ID, f.riderID, "rider reassigned: flat tyre"); err != nil {
		t.Fatal(err)
	}
	v, _ := f.svc.view(ctx, open.ID, ActorAdmin)
	if v.RiderID != nil {
		t.Fatalf("rider still set: %+v", v.RiderID)
	}
	if err := f.svc.AssignRider(ctx, open.ID, uuid.New()); err != nil {
		t.Fatalf("new rider: %v", err)
	}
}

func TestZoneFeeJoinsSurge(t *testing.T) {
	p := DefaultPricing()
	p.SurgeOn = false
	if got := withZoneFee(p, 0, "rain"); got.SurgeOn {
		t.Fatal("no fee, no surge")
	}
	got := withZoneFee(p, 1500, "traffic")
	if !got.SurgeOn || got.SurgeFeePaise != 1500 || got.SurgeReason != "demand" {
		t.Fatalf("zone fee: %+v", got)
	}
	p.SurgeOn, p.SurgeFeePaise, p.SurgeReason = true, 2000, "late_night"
	got = withZoneFee(p, 1000, "rain")
	if got.SurgeFeePaise != 3000 || got.SurgeReason != "late_night" {
		t.Fatalf("on top of surge: %+v", got)
	}
}
