package identity

import (
	"context"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/kaushik199501/food-delivery-app/backend/internal/identity/identitydb"
	"github.com/kaushik199501/food-delivery-app/backend/internal/platform/geo"
)

type fakePlaces struct{ p geo.Place }

func (f fakePlaces) Reverse(context.Context, float64, float64) (geo.Place, bool, error) {
	return f.p, f.p.Area != "", nil
}

func TestSavedAddresses(t *testing.T) {
	svc, _, _ := newTestService(t)
	ctx := context.Background()
	user := func(phone string) uuid.UUID {
		id, err := svc.q.CreatePhoneUser(ctx, identitydb.CreatePhoneUserParams{Phone: pgtype.Text{String: phone, Valid: true}, FullName: "A"})
		if err != nil {
			t.Fatal(err)
		}
		return id
	}
	ana, bob := user("+919830000201"), user("+919830000202")
	in := AddressInput{Label: "home", House: "4B", Area: "Kanak Apartments, Park Street", Landmark: "opposite Flurys", Lat: 22.5535, Lng: 88.352}

	home, err := svc.CreateAddress(ctx, ana, in)
	if err != nil {
		t.Fatal(err)
	}
	if !home.IsDefault || home.Text != "4B, Kanak Apartments, Park Street, near opposite Flurys" {
		t.Fatalf("first address: %+v", home)
	}
	in.Label, in.House = "work", "Floor 3"
	work, err := svc.CreateAddress(ctx, ana, in)
	if err != nil || work.IsDefault {
		t.Fatalf("second address should not be default: %+v %v", work, err)
	}
	// Make work the default; only one default remains.
	in.MakeDefault = true
	if _, err := svc.UpdateAddress(ctx, ana, work.ID, in); err != nil {
		t.Fatal(err)
	}
	list, _ := svc.Addresses(ctx, ana)
	if len(list) != 2 || list[0].ID != work.ID || !list[0].IsDefault || list[1].IsDefault {
		t.Fatalf("after default switch: %+v", list)
	}
	// Someone else can't touch it.
	wantCode(t, svc.DeleteAddress(ctx, bob, work.ID), "not_found")
	wantCode(t, svc.SetDefaultAddress(ctx, bob, home.ID), "not_found")
	if _, err := svc.UpdateAddress(ctx, bob, home.ID, in); err == nil {
		t.Fatal("bob updated ana's address")
	}
	// Deleting the default promotes another.
	if err := svc.DeleteAddress(ctx, ana, work.ID); err != nil {
		t.Fatal(err)
	}
	list, _ = svc.Addresses(ctx, ana)
	if len(list) != 1 || !list[0].IsDefault {
		t.Fatalf("after delete: %+v", list)
	}
	// Limit.
	in.MakeDefault = false
	for i := 0; i < maxAddresses-1; i++ {
		if _, err := svc.CreateAddress(ctx, ana, in); err != nil {
			t.Fatal(err)
		}
	}
	_, err = svc.CreateAddress(ctx, ana, in)
	wantCode(t, err, "too_many_addresses")

	// Quality check with the map.
	svc.SetPlaces(fakePlaces{geo.Place{Area: "Salt Lake, Kolkata 700091", SubLocality: "Salt Lake", Pincode: "700091"}})
	res, err := svc.CheckAddress(ctx, in)
	if err != nil || len(res.Warnings) != 1 || res.Warnings[0].Code != "pin_far_from_area" || res.Place == nil {
		t.Fatalf("check: %+v %v", res, err)
	}
}
