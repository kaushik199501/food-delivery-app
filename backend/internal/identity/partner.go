package identity

import (
	"context"
	"errors"
	"net/http"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/kaushik199501/food-delivery-app/backend/internal/identity/identitydb"
	"github.com/kaushik199501/food-delivery-app/backend/internal/platform/auth"
)

// Restaurant partners sign themselves up with email and password. The new
// account holds only the applicant role, which opens the onboarding form in
// the dashboard and nothing else; an admin's approval swaps it for
// restaurant_owner of the new restaurant.

const (
	partnerSignupPerIPPerHour = 10
)

var errEmailTaken = newErr(http.StatusConflict, "email_taken", "an account with this email already exists; log in instead")

// PartnerSignup is the body of POST /v1/auth/partner/signup.
type PartnerSignup struct {
	Email       string `json:"email"`
	FullName    string `json:"full_name"`
	Password    string `json:"password"`
	DateOfBirth string `json:"date_of_birth"`
}

// SignupPartner creates an applicant account. The person then logs in as
// usual and sets up their authenticator app.
func (s *Service) SignupPartner(ctx context.Context, in PartnerSignup, ip string) error {
	if over, err := s.lim.hit(ctx, "identity:partner-signup-ip:"+ip, partnerSignupPerIPPerHour, time.Hour); err != nil {
		return err
	} else if over {
		return errRateLimited
	}
	email, err := NormalizeEmail(in.Email)
	if err != nil {
		return invalid(err.Error())
	}
	name, err := ValidateName(in.FullName)
	if err != nil {
		return invalid(err.Error())
	}
	if err := ValidatePassword(in.Password); err != nil {
		return invalid(err.Error())
	}
	dob, err := ParseDOB(in.DateOfBirth, s.now())
	if err != nil {
		var e *Error
		if errors.As(err, &e) {
			return e
		}
		return invalid(err.Error())
	}
	hash, err := HashPassword(in.Password)
	if err != nil {
		return err
	}
	return pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		q := s.q.WithTx(tx)
		id, err := q.CreatePartnerUser(ctx, identitydb.CreatePartnerUserParams{
			Email:        pgtype.Text{String: email, Valid: true},
			PasswordHash: pgtype.Text{String: hash, Valid: true},
			FullName:     name,
			DateOfBirth:  pgtype.Date{Time: dob, Valid: true},
		})
		if isUniqueViolation(err) {
			return errEmailTaken
		}
		if err != nil {
			return err
		}
		return q.AddRole(ctx, identitydb.AddRoleParams{UserID: id, Role: auth.RoleApplicant})
	})
}

// GrantOwner makes an approved applicant the owner of their new restaurant.
// Safe to call again: the role insert ignores duplicates.
func (s *Service) GrantOwner(ctx context.Context, userID, restaurantID uuid.UUID) error {
	return pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		q := s.q.WithTx(tx)
		if _, err := q.GetUserByID(ctx, userID); errors.Is(err, pgx.ErrNoRows) {
			return newErr(http.StatusNotFound, "not_found", "no such user")
		} else if err != nil {
			return err
		}
		if err := q.AddRole(ctx, identitydb.AddRoleParams{
			UserID: userID, Role: auth.RoleRestaurantOwner, ScopeID: uuid.NullUUID{UUID: restaurantID, Valid: true},
		}); err != nil {
			return err
		}
		return q.RemoveRole(ctx, identitydb.RemoveRoleParams{UserID: userID, Role: auth.RoleApplicant})
	})
}
