package orders

import (
	"context"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

func TestGroupOrder(t *testing.T) {
	f := setup(t)
	ctx := context.Background()
	f.svc.SetWebURL("https://food.test")
	host, _ := f.customer.UserID()
	guest, _ := f.other.UserID()
	stranger := uuid.New()

	g, err := f.svc.StartGroup(ctx, host, f.restaurant, "  Asha   Sen ", []CartLine{{ItemID: f.biryani, Quantity: 1}})
	if err != nil {
		t.Fatal(err)
	}
	if g.HostName != "Asha Sen" || !g.IsHost || g.ItemsTotalPaise != 34000 || g.URL != "https://food.test/g/"+g.Code {
		t.Fatalf("started %+v", g)
	}
	// Before joining you see the invitation, not who ordered what.
	seen, err := f.svc.Group(ctx, guest, g.Code)
	if err != nil || seen.Joined || len(seen.People) != 0 || seen.HostName != "Asha Sen" {
		t.Fatalf("invitation %+v %v", seen, err)
	}
	if _, err := f.svc.SetGroupLines(ctx, guest, g.Code, nil); err == nil {
		t.Fatal("only members can add dishes")
	}
	if _, err := f.svc.JoinGroup(ctx, guest, g.Code, "Rahul"); err != nil {
		t.Fatal(err)
	}
	// The same dish as the host's stays a line of its own.
	if _, err := f.svc.SetGroupLines(ctx, guest, g.Code, []CartLine{{ItemID: f.biryani, Quantity: 1}, {ItemID: f.kebab, Quantity: 1}}); err != nil {
		t.Fatal(err)
	}
	if g, err = f.svc.SetGroupDone(ctx, guest, g.Code, true); err != nil || !g.People[1].Done || g.ItemsTotalPaise != 94000 {
		t.Fatalf("done %+v %v", g, err)
	}
	if g, _ = f.svc.SetGroupLines(ctx, guest, g.Code, []CartLine{{ItemID: f.kebab, Quantity: 1}}); g.People[1].Done {
		t.Error("changing dishes means not done yet")
	}

	req := PlaceRequest{Cart: f.cart(), PaymentMethod: "cod", IdempotencyKey: "group-order-1"}
	req.GroupCode, req.Lines, req.RestaurantID = g.Code, nil, uuid.Nil
	_, err = f.svc.Place(ctx, host, req)
	wantErr(t, err, "group_not_locked")
	_, err = f.svc.SetGroupStatus(ctx, guest, g.Code, GroupLocked)
	wantErr(t, err, "forbidden")
	if _, err = f.svc.SetGroupStatus(ctx, host, g.Code, GroupLocked); err != nil {
		t.Fatal(err)
	}
	_, err = f.svc.SetGroupLines(ctx, guest, g.Code, nil)
	wantErr(t, err, "group_locked")
	_, err = f.svc.JoinGroup(ctx, stranger, g.Code, "Late")
	wantErr(t, err, "group_locked")
	_, err = f.svc.Quote(ctx, guest, req.Cart)
	wantErr(t, err, "group_not_found") // only the host can order it

	q, err := f.svc.Quote(ctx, host, req.Cart)
	if err != nil || len(q.Split) != 2 || q.Split[0].SharePaise+q.Split[1].SharePaise != q.Bill.TotalPaise || q.Split[0].ItemsPaise != 34000 {
		t.Fatalf("quote split %+v %v", q, err)
	}
	o, err := f.svc.Place(ctx, host, req)
	if err != nil {
		t.Fatal(err)
	}
	if again, err := f.svc.Place(ctx, host, req); err != nil || again.ID != o.ID {
		t.Fatalf("a retry returns the same order: %v", err)
	}
	if len(o.Items) != 2 || o.Items[1].ForName != "Rahul" || len(o.Split) != 2 {
		t.Fatalf("order %+v", o)
	}
	board, err := f.svc.RestaurantBoard(ctx, f.owner, f.restaurant)
	if err != nil || board[0].Items[0].ForName != "Asha Sen" || board[0].Split != nil {
		t.Fatalf("the kitchen sees names to pack by, not the split: %+v %v", board, err)
	}
	seen, err = f.svc.Group(ctx, guest, g.Code)
	if err != nil || seen.Status != GroupOrdered || seen.Order == nil || seen.Order.ID != nil || seen.People[1].SharePaise != o.Split[1].SharePaise {
		t.Fatalf("guest after ordering %+v %v", seen, err)
	}
	_, err = f.svc.SetGroupStatus(ctx, host, g.Code, GroupCancelled)
	wantErr(t, err, "group_over")

	// A guest who deletes their account leaves the order without their name.
	if err := pgx.BeginFunc(ctx, f.svc.pool, func(tx pgx.Tx) error { return f.svc.Erase(ctx, tx, guest) }); err != nil {
		t.Fatal(err)
	}
	if v, _ := f.svc.view(ctx, o.ID, ActorCustomer); v.Items[1].ForName != "" {
		t.Error("the name should be gone")
	}
}

func TestGroupHostRules(t *testing.T) {
	f := setup(t)
	ctx := context.Background()
	host, _ := f.customer.UserID()
	guest, _ := f.other.UserID()
	first, err := f.svc.StartGroup(ctx, host, f.restaurant, "Asha", nil)
	if err != nil {
		t.Fatal(err)
	}
	g, err := f.svc.StartGroup(ctx, host, f.restaurant, "Asha", nil)
	if err != nil {
		t.Fatal(err)
	}
	if v, _ := f.svc.Group(ctx, host, first.Code); v.Status != GroupCancelled {
		t.Errorf("one group at a time, the first is %s", v.Status)
	}
	if _, err = f.svc.JoinGroup(ctx, guest, g.Code, "Rahul"); err != nil {
		t.Fatal(err)
	}
	_, err = f.svc.LeaveGroup(ctx, guest, g.Code, host)
	wantErr(t, err, "forbidden")
	if v, err := f.svc.LeaveGroup(ctx, host, g.Code, guest); err != nil || len(v.People) != 1 {
		t.Fatalf("host takes a guest out: %+v %v", v, err)
	}
	// An empty shared cart can't be ordered.
	if _, err = f.svc.SetGroupStatus(ctx, host, g.Code, GroupLocked); err != nil {
		t.Fatal(err)
	}
	req := PlaceRequest{Cart: f.cart(), PaymentMethod: "cod", IdempotencyKey: "group-order-2"}
	req.GroupCode = g.Code
	_, err = f.svc.Place(ctx, host, req)
	wantErr(t, err, "invalid_request")
	if _, err := f.svc.pool.Exec(ctx, `UPDATE orders.groups SET expires_at = now() - interval '1 minute' WHERE code = $1`, g.Code); err != nil {
		t.Fatal(err)
	}
	_, err = f.svc.JoinGroup(ctx, guest, g.Code, "Rahul")
	wantErr(t, err, "group_over")
}
