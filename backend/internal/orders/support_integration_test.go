package orders

import (
	"bytes"
	"context"
	"encoding/json"
	"image"
	"image/color"
	"image/png"
	"testing"

	"github.com/google/uuid"

	"github.com/kaushik199501/food-delivery-app/backend/internal/platform/auth"
	"github.com/kaushik199501/food-delivery-app/backend/internal/platform/blob"
)

// delivered places a cash order and takes it all the way to the door.
func (f *fixture) delivered(t *testing.T, ctx context.Context) *OrderView {
	t.Helper()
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
	trips, _ := f.svc.RiderTrips(ctx, f.riderID)
	if _, err := f.svc.Transition(ctx, f.owner, o.ID, Change{To: StatusPickedUp, OTP: trips[0].PickupOTP}); err != nil {
		t.Fatal(err)
	}
	if _, err := f.svc.Transition(ctx, f.rider, o.ID, Change{To: StatusDelivered, OTP: o.DeliveryOTP}); err != nil {
		t.Fatal(err)
	}
	return o
}

func testPhoto(t *testing.T) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, 200, 150))
	for x := 0; x < 200; x++ {
		img.Set(x, x%150, color.RGBA{200, 80, 20, 255})
	}
	var b bytes.Buffer
	if err := png.Encode(&b, img); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

func ticketEvents(t *testing.T, f *fixture, ctx context.Context) []TicketEvent {
	t.Helper()
	rows, err := f.svc.pool.Query(ctx, `SELECT payload FROM orders.outbox WHERE topic = $1 ORDER BY id`, TopicTicket)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var out []TicketEvent
	for rows.Next() {
		var b []byte
		var e TicketEvent
		if err := rows.Scan(&b); err != nil || json.Unmarshal(b, &e) != nil {
			t.Fatal(err)
		}
		out = append(out, e)
	}
	return out
}

func TestComplaints(t *testing.T) {
	f := setup(t)
	ctx := context.Background()
	f.svc.SetBlobs(blob.Disk{Dir: t.TempDir()})
	if _, err := f.svc.pool.Exec(ctx, `DELETE FROM orders.settings WHERE key = 'support'`); err != nil {
		t.Fatal(err)
	}
	cid, _ := f.customer.UserID()
	admin := claims("admin", auth.Role{Name: auth.RoleAdmin})
	agent, _ := admin.UserID()

	// ---- Missing kebab: refunded at once, to the wallet (cash order) ----
	o := f.delivered(t, ctx)
	h, err := f.svc.HelpFor(ctx, cid, o.ID)
	if err != nil || len(h.Issues) != len(allIssues) || h.ComplainUntil == nil || h.Ticket != nil {
		t.Fatalf("help: %+v %v", h, err)
	}
	if _, err := f.svc.HelpFor(ctx, uuid.New(), o.ID); err == nil {
		t.Fatal("someone else's order")
	}
	_, err = f.svc.OpenTicket(ctx, cid, o.ID, TicketInput{Issue: IssueMissing}, nil)
	wantErr(t, err, "pick_items")
	kebab := int32(0)
	for _, it := range o.Items {
		if it.Name == "Reshmi Kebab" {
			kebab = it.LineNo
		}
	}
	_, err = f.svc.OpenTicket(ctx, cid, o.ID, TicketInput{Issue: IssueMissing, Items: []claimedLine{{LineNo: kebab, Quantity: 2}}}, nil)
	wantErr(t, err, "invalid_request") // only one was ordered
	tk, err := f.svc.OpenTicket(ctx, cid, o.ID, TicketInput{Issue: IssueMissing, Items: []claimedLine{{LineNo: kebab, Quantity: 1}}, Note: "No kebab in the bag"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if tk.Status != "resolved" || !tk.Auto || tk.RefundPaise != 26000 || tk.RefundTo != "wallet" || tk.Fault != "restaurant" ||
		tk.RestaurantChargePaise != 26000 || tk.RestaurantStatus != "pending" || len(tk.Items) != 1 || tk.Items[0].Name != "Reshmi Kebab" {
		t.Fatalf("auto refund: %+v", tk)
	}
	w, _ := f.pay.Wallet(ctx, cid, 0)
	if w.BalancePaise != 26000 {
		t.Fatalf("wallet %d", w.BalancePaise)
	}
	_, err = f.svc.OpenTicket(ctx, cid, o.ID, TicketInput{Issue: IssueOther, Note: "and another thing"}, nil)
	wantErr(t, err, "already_reported")
	if h, _ := f.svc.HelpFor(ctx, cid, o.ID); h.Ticket == nil || len(h.Issues) != 0 {
		t.Fatalf("help after a complaint: %+v", h)
	}

	// The restaurant disputes; support gives the charge back.
	list, pending, err := f.svc.RestaurantTickets(ctx, f.owner, f.restaurant, 10, 0)
	if err != nil || len(list) != 1 || pending != 1 || list[0].CustomerID != nil {
		t.Fatalf("restaurant list: %+v %d %v", list, pending, err)
	}
	if _, _, err := f.svc.RestaurantTickets(ctx, f.owner, uuid.New(), 10, 0); err == nil {
		t.Fatal("another restaurant's complaints")
	}
	_, err = f.svc.RespondToTicket(ctx, f.owner, tk.ID, false, "")
	wantErr(t, err, "invalid_request")
	if _, err := f.svc.RespondToTicket(ctx, f.owner, tk.ID, false, "The kebab was packed; see the bag seal photo"); err != nil {
		t.Fatal(err)
	}
	_, err = f.svc.RespondToTicket(ctx, f.owner, tk.ID, true, "")
	wantErr(t, err, "no_answer_needed")
	disputed, _ := f.svc.AdminTickets(ctx, "disputed", 10, 0)
	if len(disputed) != 1 || disputed[0].RestaurantNote == "" || disputed[0].EscalatedReason != "" {
		t.Fatalf("disputed: %+v", disputed)
	}
	if v, err := f.svc.SettleDispute(ctx, tk.ID, true, "Bag seal intact; waived."); err != nil || v.RestaurantStatus != "waived" {
		t.Fatalf("waive: %+v %v", v, err)
	}
	ev := ticketEvents(t, f, ctx)
	if len(ev) != 2 || ev[0].Action != "resolved" || ev[0].RefundPaise != 26000 || ev[1].Action != "charge_waived" || ev[1].RestaurantChargePaise != 26000 {
		t.Fatalf("events: %+v", ev)
	}

	// ---- Wrong biryanis: photo needed, over the automatic limit, an agent refunds ----
	o2 := f.delivered(t, ctx)
	biryani := int32(0)
	for _, it := range o2.Items {
		if it.Name == "Mutton Biryani" {
			biryani = it.LineNo
		}
	}
	in := TicketInput{Issue: IssueWrong, Items: []claimedLine{{LineNo: biryani, Quantity: 2}}, Note: "Got veg biryani"}
	_, err = f.svc.OpenTicket(ctx, cid, o2.ID, in, nil)
	wantErr(t, err, "photo_needed")
	_, err = f.svc.OpenTicket(ctx, cid, o2.ID, in, [][]byte{[]byte("not a photo")})
	wantErr(t, err, "bad_photo")
	tk2, err := f.svc.OpenTicket(ctx, cid, o2.ID, in, [][]byte{testPhoto(t)})
	if err != nil || tk2.Status != "open" || tk2.Photos != 1 || tk2.ClaimedPaise != 68000 || tk2.ReplyBy == nil {
		t.Fatalf("escalated: %+v %v", tk2, err)
	}
	if b, err := f.svc.TicketPhoto(ctx, f.owner, tk2.ID, 0); err != nil || len(b) < 100 || b[0] != 0xFF {
		t.Fatalf("owner sees the photo as JPEG: %v", err)
	}
	if _, err := f.svc.TicketPhoto(ctx, f.other, tk2.ID, 0); err == nil {
		t.Fatal("another customer saw the photo")
	}
	queue, _ := f.svc.AdminTickets(ctx, "open", 10, 0)
	if len(queue) != 1 || queue[0].EscalatedReason == "" || queue[0].CustomerID == nil {
		t.Fatalf("queue: %+v", queue)
	}
	detail, err := f.svc.GetTicket(ctx, admin, tk2.ID)
	if err != nil || detail.RefundUse == nil || detail.RefundUse.Count != 1 {
		t.Fatalf("detail: %+v %v", detail, err)
	}
	_, err = f.svc.DecideTicket(ctx, agent, tk2.ID, Decision{RefundPaise: o2.Bill.TotalPaise + 1, Fault: "restaurant", Note: "Sorry"})
	wantErr(t, err, "invalid_request")
	done, err := f.svc.DecideTicket(ctx, agent, tk2.ID, Decision{RefundPaise: 68000, Fault: "restaurant", Note: "Sorry about the mix-up."})
	if err != nil || done.Status != "resolved" || done.Auto || done.RestaurantChargePaise != 68000 || done.RefundTo != "wallet" {
		t.Fatalf("decided: %+v %v", done, err)
	}
	_, err = f.svc.DecideTicket(ctx, agent, tk2.ID, Decision{RefundPaise: 1, Fault: "none", Note: "again"})
	wantErr(t, err, "already_resolved")

	// ---- Quality: turned down; doesn't count as a refund ----
	o3 := f.delivered(t, ctx)
	tk3, err := f.svc.OpenTicket(ctx, cid, o3.ID, TicketInput{Issue: IssueQuality, Items: []claimedLine{{LineNo: biryani, Quantity: 1}}}, [][]byte{testPhoto(t)})
	if err != nil || tk3.Status != "open" {
		t.Fatalf("quality: %+v %v", tk3, err)
	}
	no, err := f.svc.DecideTicket(ctx, agent, tk3.ID, Decision{Fault: "none", Note: "The photo shows the dish as made."})
	if err != nil || no.Status != "rejected" || no.RestaurantStatus != "none" {
		t.Fatalf("turned down: %+v %v", no, err)
	}
	if u, _ := f.svc.RefundUse(ctx, cid); u.Count != 2 || u.Paise != 94000 {
		t.Fatalf("refund use: %+v", u)
	}

	// ---- Too late for food problems; money questions still go through ----
	o4 := f.delivered(t, ctx)
	if _, err := f.svc.pool.Exec(ctx, `UPDATE orders.orders SET delivered_at = now() - interval '3 days' WHERE id = $1`, o4.ID); err != nil {
		t.Fatal(err)
	}
	_, err = f.svc.OpenTicket(ctx, cid, o4.ID, TicketInput{Issue: IssueMissing, Items: []claimedLine{{LineNo: kebab, Quantity: 1}}}, nil)
	wantErr(t, err, "too_late")
	if tk4, err := f.svc.OpenTicket(ctx, cid, o4.ID, TicketInput{Issue: IssuePayment, Note: "Charged twice?"}, nil); err != nil || tk4.Status != "open" {
		t.Fatalf("payment question: %+v %v", tk4, err)
	}
}
