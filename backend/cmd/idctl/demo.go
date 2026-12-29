package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/kaushik199501/food-delivery-app/backend/internal/identity"
	"github.com/kaushik199501/food-delivery-app/backend/internal/identity/identitydb"
	"github.com/kaushik199501/food-delivery-app/backend/internal/platform/auth"
)

// Demo logins, listed in docs/demo.md. The passwords are public on purpose:
// these accounts exist only on dev and test machines.
const (
	DemoRestaurantSlug = "park-street-thakurbari"
	demoAdminEmail     = "admin@demo.test"
	demoAdminPassword  = "Demo-Admin-2027"
	demoOwnerEmail     = "owner@demo.test"
	demoOwnerPassword  = "Demo-Kitchen-2027"
)

type demoRider struct{ phone, name, dob string }

var demoRiders = []demoRider{
	{"9830000101", "Ravi Mondal", "1996-03-14"},
	{"9830000102", "Sumit Pal", "1999-08-02"},
}

// demo creates the demo logins if they don't exist yet. Safe to run again.
func demo() error {
	if os.Getenv("APP_ENV") == "production" {
		return errors.New("demo accounts are refused when APP_ENV=production")
	}
	return withTx(func(ctx context.Context, tx pgx.Tx) error {
		q := identitydb.New(tx)
		var restaurantID uuid.UUID
		err := tx.QueryRow(ctx, `SELECT id FROM catalog.restaurants WHERE slug = $1`, DemoRestaurantSlug).Scan(&restaurantID)
		if errors.Is(err, pgx.ErrNoRows) {
			return errors.New("seed the restaurants first (make seed)")
		} else if err != nil {
			return err
		}
		if err := demoStaff(ctx, q, demoAdminEmail, "Demo Admin", demoAdminPassword, auth.RoleAdmin, uuid.NullUUID{}); err != nil {
			return err
		}
		owner := uuid.NullUUID{UUID: restaurantID, Valid: true}
		if err := demoStaff(ctx, q, demoOwnerEmail, "Demo Owner", demoOwnerPassword, auth.RoleRestaurantOwner, owner); err != nil {
			return err
		}
		for _, r := range demoRiders {
			if err := demoRiderAccount(ctx, tx, q, r); err != nil {
				return err
			}
		}
		fmt.Printf("demo logins ready: admin %s, restaurant %s (Thakurbari Kitchen), riders %s and %s\n",
			demoAdminEmail, demoOwnerEmail, demoRiders[0].phone, demoRiders[1].phone)
		return nil
	})
}

func demoStaff(ctx context.Context, q *identitydb.Queries, email, name, pw, role string, scope uuid.NullUUID) error {
	if _, err := q.GetStaffByEmail(ctx, pgtype.Text{String: email, Valid: true}); err == nil {
		return nil
	} else if !errors.Is(err, pgx.ErrNoRows) {
		return err
	}
	hash, err := identity.HashPassword(pw)
	if err != nil {
		return err
	}
	id, err := q.CreateStaffUser(ctx, identitydb.CreateStaffUserParams{
		Email: pgtype.Text{String: email, Valid: true}, PasswordHash: pgtype.Text{String: hash, Valid: true}, FullName: name,
	})
	if err != nil {
		return err
	}
	return q.AddRole(ctx, identitydb.AddRoleParams{UserID: id, Role: role, ScopeID: scope})
}

// demoRiderAccount creates the rider login and marks their documents as
// done (in dispatch.riders), so demo riders can go online straight away.
func demoRiderAccount(ctx context.Context, tx pgx.Tx, q *identitydb.Queries, r demoRider) error {
	phone, err := identity.NormalizePhone(r.phone)
	if err != nil {
		return err
	}
	var id uuid.UUID
	if u, err := q.GetUserByPhone(ctx, pgtype.Text{String: phone, Valid: true}); err == nil {
		id = u.ID
	} else if !errors.Is(err, pgx.ErrNoRows) {
		return err
	} else if id, err = newDemoRider(ctx, q, phone, r); err != nil {
		return err
	}
	_, err = tx.Exec(ctx, `
		INSERT INTO dispatch.riders (rider_id, full_name, vehicle, vehicle_number, kyc_status, kyc_masked, kyc_checks, kyc_at)
		VALUES ($1, $2, 'scooter', 'WB02DM0101', 'verified', '{"pan": "•••• 234F", "bank_account": "•••• 4321", "ifsc": "SBIN0001234"}',
		        '{"pan": {"status": "verified", "note": "Demo account", "simulated": true}, "bank": {"status": "verified", "note": "Demo account", "simulated": true}}', now())
		ON CONFLICT (rider_id) DO NOTHING`, id, r.name)
	return err
}

func newDemoRider(ctx context.Context, q *identitydb.Queries, phone string, r demoRider) (uuid.UUID, error) {
	dob, err := identity.ParseDOB(r.dob, time.Now())
	if err != nil {
		return uuid.Nil, err
	}
	id, err := q.CreatePhoneUser(ctx, identitydb.CreatePhoneUserParams{
		Phone: pgtype.Text{String: phone, Valid: true}, FullName: r.name, DateOfBirth: pgtype.Date{Time: dob, Valid: true},
	})
	if err != nil {
		return uuid.Nil, err
	}
	return id, q.AddRole(ctx, identitydb.AddRoleParams{UserID: id, Role: auth.RoleRider})
}
