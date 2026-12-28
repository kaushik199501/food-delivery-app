package identity

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"math/big"
	"net/http"
	"slices"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/kaushik199501/food-delivery-app/backend/internal/identity/identitydb"
	"github.com/kaushik199501/food-delivery-app/backend/internal/platform/auth"
)

// Staff accounts and the audit log (#30). Only admins reach these.

// StaffMember is one person who can use the admin panel.
type StaffMember struct {
	ID          uuid.UUID `json:"id"`
	Email       string    `json:"email"`
	FullName    string    `json:"full_name"`
	Status      string    `json:"status"`
	TOTPEnabled bool      `json:"totp_enabled"`
	Roles       []string  `json:"roles"`
	CreatedAt   time.Time `json:"created_at"`
}

// NewStaff is what an admin fills in to add a colleague.
type NewStaff struct {
	Email    string   `json:"email"`
	FullName string   `json:"full_name"`
	Roles    []string `json:"roles"`
}

// CreatedStaff carries the one-time password to hand over in person. The new
// colleague sets up their authenticator app at first login.
type CreatedStaff struct {
	StaffMember
	TemporaryPassword string `json:"temporary_password"`
}

var (
	errNoRoles   = newErr(http.StatusBadRequest, "invalid_request", "pick at least one area")
	errLastAdmin = newErr(http.StatusConflict, "last_admin", "keep at least one admin")
	errOwnRoles  = newErr(http.StatusConflict, "own_account", "ask another admin to change your own roles")
)

func validStaffRoles(roles []string) ([]string, error) {
	out := []string{}
	for _, r := range roles {
		if !slices.Contains(auth.StaffRoles, r) {
			return nil, invalid("unknown staff role " + r)
		}
		if !slices.Contains(out, r) {
			out = append(out, r)
		}
	}
	if len(out) == 0 {
		return nil, errNoRoles
	}
	slices.Sort(out)
	return out, nil
}

// ListStaff returns everyone with an admin-panel role.
func (s *Service) ListStaff(ctx context.Context) ([]StaffMember, error) {
	rows, err := s.q.ListStaff(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]StaffMember, 0, len(rows))
	for _, r := range rows {
		out = append(out, StaffMember{ID: r.ID, Email: r.Email.String, FullName: r.FullName, Status: r.Status,
			TOTPEnabled: r.TotpEnabled, Roles: r.Roles, CreatedAt: r.CreatedAt.Time})
	}
	return out, nil
}

// CreateStaff adds a colleague with a temporary password.
func (s *Service) CreateStaff(ctx context.Context, in NewStaff) (*CreatedStaff, error) {
	email, err := NormalizeEmail(in.Email)
	if err != nil {
		return nil, invalid(err.Error())
	}
	name, err := ValidateName(in.FullName)
	if err != nil {
		return nil, invalid(err.Error())
	}
	roles, err := validStaffRoles(in.Roles)
	if err != nil {
		return nil, err
	}
	pw := temporaryPassword()
	hash, err := HashPassword(pw)
	if err != nil {
		return nil, err
	}
	var id uuid.UUID
	err = pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		q := s.q.WithTx(tx)
		id, err = q.CreateStaffUser(ctx, identitydb.CreateStaffUserParams{
			Email: pgtype.Text{String: email, Valid: true}, PasswordHash: pgtype.Text{String: hash, Valid: true}, FullName: name,
		})
		if isUniqueViolation(err) {
			return errEmailTaken
		}
		if err != nil {
			return err
		}
		for _, r := range roles {
			if err := q.AddRole(ctx, identitydb.AddRoleParams{UserID: id, Role: r}); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return &CreatedStaff{
		StaffMember:       StaffMember{ID: id, Email: email, FullName: name, Status: "active", Roles: roles, CreatedAt: s.now()},
		TemporaryPassword: pw,
	}, nil
}

// SetStaffRoles replaces a colleague's admin-panel roles. An empty list
// removes their access. Admins can't change their own roles, and the last
// active admin can't lose the role.
func (s *Service) SetStaffRoles(ctx context.Context, by, id uuid.UUID, roles []string) error {
	if by == id {
		return errOwnRoles
	}
	clean := []string{}
	if len(roles) > 0 {
		var err error
		if clean, err = validStaffRoles(roles); err != nil {
			return err
		}
	}
	return pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		q := s.q.WithTx(tx)
		if _, err := q.GetUserByID(ctx, id); errors.Is(err, pgx.ErrNoRows) {
			return newErr(http.StatusNotFound, "not_found", "no such user")
		} else if err != nil {
			return err
		}
		if err := q.RemoveStaffRoles(ctx, id); err != nil {
			return err
		}
		for _, r := range clean {
			if err := q.AddRole(ctx, identitydb.AddRoleParams{UserID: id, Role: r}); err != nil {
				return err
			}
		}
		n, err := q.CountAdmins(ctx)
		if err != nil {
			return err
		}
		if n == 0 {
			return errLastAdmin
		}
		return nil
	})
}

// temporaryPassword is 16 easy-to-read characters (no 0/O, 1/l).
func temporaryPassword() string {
	const alphabet = "abcdefghijkmnpqrstuvwxyzABCDEFGHJKLMNPQRSTUVWXYZ23456789"
	b := make([]byte, 16)
	for i := range b {
		n, err := rand.Int(rand.Reader, big.NewInt(int64(len(alphabet))))
		if err != nil {
			panic(err) // the system's random source failed
		}
		b[i] = alphabet[n.Int64()]
	}
	return string(b[:4]) + "-" + string(b[4:8]) + "-" + string(b[8:12]) + "-" + string(b[12:])
}

// AuditEvent is one change a staff member made.
type AuditEvent struct {
	ID         int64           `json:"id"`
	At         time.Time       `json:"at"`
	ActorID    uuid.UUID       `json:"actor_id"`
	ActorName  string          `json:"actor_name"`
	ActorEmail string          `json:"actor_email"`
	Roles      []string        `json:"roles"`
	Service    string          `json:"service"`
	Method     string          `json:"method"`
	Path       string          `json:"path"`
	Status     int             `json:"status"`
	Body       json.RawMessage `json:"body,omitempty"`
	IP         string          `json:"ip"`
}

// AuditLog pages back through the audit log, newest first.
func (s *Service) AuditLog(ctx context.Context, actor *uuid.UUID, beforeID int64, limit int32) ([]AuditEvent, error) {
	p := identitydb.AuditEventsParams{MaxRows: limit}
	if actor != nil {
		p.ActorID = uuid.NullUUID{UUID: *actor, Valid: true}
	}
	if beforeID > 0 {
		p.BeforeID = pgtype.Int8{Int64: beforeID, Valid: true}
	}
	rows, err := s.q.AuditEvents(ctx, p)
	if err != nil {
		return nil, err
	}
	out := make([]AuditEvent, 0, len(rows))
	for _, r := range rows {
		out = append(out, AuditEvent{ID: r.ID, At: r.At.Time, ActorID: r.ActorID, ActorName: r.ActorName, ActorEmail: r.ActorEmail,
			Roles: r.Roles, Service: r.Service, Method: r.Method, Path: r.Path, Status: int(r.Status), Body: r.Body, IP: r.Ip})
	}
	return out, nil
}
