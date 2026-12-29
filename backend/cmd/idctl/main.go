// Command idctl manages accounts that can't sign themselves up:
// restaurant staff, admins and riders. It also generates dev secrets.
//
//	idctl keygen
//	IDCTL_PASSWORD=... idctl create-staff -email a@b.in -name "Asha" -role admin
//	IDCTL_PASSWORD=... idctl create-staff -email o@r.in -name "Owner" -role restaurant_owner -scope <restaurant-id>
//	idctl create-rider -phone 9830012345 -name "Ravi" -dob 1998-04-02
//	idctl demo   # demo logins for testing (refused when APP_ENV=production)
package main

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"flag"
	"fmt"
	"os"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/kaushik199501/food-delivery-app/backend/internal/identity"
	"github.com/kaushik199501/food-delivery-app/backend/internal/identity/identitydb"
	"github.com/kaushik199501/food-delivery-app/backend/internal/platform/auth"
	"github.com/kaushik199501/food-delivery-app/backend/internal/platform/config"
	"github.com/kaushik199501/food-delivery-app/backend/internal/platform/db"
)

func main() {
	if len(os.Args) < 2 {
		usage()
	}
	var err error
	switch os.Args[1] {
	case "keygen":
		err = keygen()
	case "create-staff":
		err = createStaff(os.Args[2:])
	case "demo":
		err = demo()
	case "create-rider":
		err = createRider(os.Args[2:])
	default:
		usage()
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "idctl:", err)
		os.Exit(1)
	}
}

func usage() {
	fmt.Fprintln(os.Stderr, "usage: idctl keygen | create-staff | create-rider | demo (see -h)")
	os.Exit(2)
}

func keygen() error {
	rnd := func(n int) string {
		b := make([]byte, n)
		_, _ = rand.Read(b)
		return base64.StdEncoding.EncodeToString(b)
	}
	jwtSeed := rnd(32)
	s, err := auth.NewSigner(jwtSeed)
	if err != nil {
		return err
	}
	fmt.Printf("AUTH_JWT_PRIVATE_KEY=%s\nAUTH_JWT_PUBLIC_KEY=%s\nIDENTITY_ENC_KEY=%s\nIDENTITY_OTP_PEPPER=%s\nKYC_ENCRYPTION_KEY=%s\n",
		jwtSeed, s.PublicKeyB64(), rnd(32), rnd(32), rnd(32))
	return nil
}

func withQueries(fn func(ctx context.Context, q *identitydb.Queries) error) error {
	return withTx(func(ctx context.Context, tx pgx.Tx) error { return fn(ctx, identitydb.New(tx)) })
}

func withTx(fn func(ctx context.Context, tx pgx.Tx) error) error {
	url, err := config.MustEnv("DATABASE_URL")
	if err != nil {
		return err
	}
	ctx := context.Background()
	pool, err := db.Open(ctx, url)
	if err != nil {
		return err
	}
	defer pool.Close()
	return pgx.BeginFunc(ctx, pool, func(tx pgx.Tx) error { return fn(ctx, tx) })
}

func createStaff(args []string) error {
	fs := flag.NewFlagSet("create-staff", flag.ExitOnError)
	email := fs.String("email", "", "login email")
	name := fs.String("name", "", "full name")
	role := fs.String("role", "", "admin | restaurant_owner | restaurant_manager | restaurant_staff")
	scope := fs.String("scope", "", "restaurant ID (restaurant roles only)")
	_ = fs.Parse(args)

	e, err := identity.NormalizeEmail(*email)
	if err != nil {
		return err
	}
	n, err := identity.ValidateName(*name)
	if err != nil {
		return err
	}
	pw := os.Getenv("IDCTL_PASSWORD")
	if err := identity.ValidatePassword(pw); err != nil {
		return fmt.Errorf("IDCTL_PASSWORD: %w", err)
	}
	scopeID := uuid.NullUUID{}
	switch *role {
	case auth.RoleAdmin, auth.RoleStaffOps, auth.RoleStaffSupport, auth.RoleStaffCatalog, auth.RoleStaffFinance, auth.RoleStaffMarketing:
		if *scope != "" {
			return errors.New("admin and staff roles are not scoped")
		}
	case auth.RoleRestaurantOwner, auth.RoleRestaurantManager, auth.RoleRestaurantStaff:
		id, err := uuid.Parse(*scope)
		if err != nil {
			return errors.New("restaurant roles need -scope <restaurant id>")
		}
		scopeID = uuid.NullUUID{UUID: id, Valid: true}
	default:
		return errors.New("-role must be admin, staff_ops, staff_support, staff_catalog, staff_finance, staff_marketing, restaurant_owner, restaurant_manager or restaurant_staff")
	}
	hash, err := identity.HashPassword(pw)
	if err != nil {
		return err
	}
	return withQueries(func(ctx context.Context, q *identitydb.Queries) error {
		id, err := q.CreateStaffUser(ctx, identitydb.CreateStaffUserParams{
			Email: pgtype.Text{String: e, Valid: true}, PasswordHash: pgtype.Text{String: hash, Valid: true}, FullName: n,
		})
		if err != nil {
			return err
		}
		if err := q.AddRole(ctx, identitydb.AddRoleParams{UserID: id, Role: *role, ScopeID: scopeID}); err != nil {
			return err
		}
		fmt.Printf("created %s %s (%s); 2FA is set up at first login\n", *role, e, id)
		return nil
	})
}

func createRider(args []string) error {
	fs := flag.NewFlagSet("create-rider", flag.ExitOnError)
	phone := fs.String("phone", "", "mobile number")
	name := fs.String("name", "", "full name")
	dob := fs.String("dob", "", "date of birth YYYY-MM-DD")
	_ = fs.Parse(args)

	p, err := identity.NormalizePhone(*phone)
	if err != nil {
		return err
	}
	n, err := identity.ValidateName(*name)
	if err != nil {
		return err
	}
	d, err := identity.ParseDOB(*dob, time.Now())
	if err != nil {
		return err
	}
	return withQueries(func(ctx context.Context, q *identitydb.Queries) error {
		id, err := q.CreatePhoneUser(ctx, identitydb.CreatePhoneUserParams{
			Phone: pgtype.Text{String: p, Valid: true}, FullName: n, DateOfBirth: pgtype.Date{Time: d, Valid: true},
		})
		if err != nil {
			return err
		}
		if err := q.AddRole(ctx, identitydb.AddRoleParams{UserID: id, Role: auth.RoleRider}); err != nil {
			return err
		}
		fmt.Printf("created rider %s (%s)\n", p, id)
		return nil
	})
}
