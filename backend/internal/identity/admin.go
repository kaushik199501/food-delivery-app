package identity

import (
	"context"
	"net/http"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/kaushik199501/food-delivery-app/backend/internal/identity/identitydb"
	"github.com/kaushik199501/food-delivery-app/backend/internal/platform/auth"
	"github.com/kaushik199501/food-delivery-app/backend/internal/platform/httpx"
)

// AdminUser is one row of the admin user list.
type AdminUser struct {
	ID        uuid.UUID   `json:"id"`
	FullName  string      `json:"full_name"`
	Phone     string      `json:"phone,omitempty"`
	Email     string      `json:"email,omitempty"`
	Status    string      `json:"status"`
	Roles     []auth.Role `json:"roles"`
	CreatedAt time.Time   `json:"created_at"`
}

var errBadStatus = newErr(http.StatusBadRequest, "invalid_request", "status must be active or disabled")

// AdminUsers lists users newest first. role narrows to one role; q matches
// name, phone or email. Roles for the page come from one query.
func (s *Service) AdminUsers(ctx context.Context, role, q string, p httpx.Page) ([]AdminUser, bool, error) {
	arg := identitydb.AdminListUsersParams{MaxResults: int32(p.Limit + 1), Skip: int32(p.Offset)}
	if role != "" {
		arg.Role = pgtype.Text{String: role, Valid: true}
	}
	if q = strings.TrimSpace(q); q != "" {
		arg.Q = pgtype.Text{String: q, Valid: true}
	}
	rows, err := s.q.AdminListUsers(ctx, arg)
	if err != nil {
		return nil, false, err
	}
	rows, more := httpx.Trim(rows, p)
	ids := make([]uuid.UUID, len(rows))
	for i, r := range rows {
		ids[i] = r.ID
	}
	roleRows, err := s.q.ListRolesForUsers(ctx, ids)
	if err != nil {
		return nil, false, err
	}
	byUser := map[uuid.UUID][]identitydb.ListRolesRow{}
	for _, r := range roleRows {
		byUser[r.UserID] = append(byUser[r.UserID], identitydb.ListRolesRow{Role: r.Role, ScopeID: r.ScopeID})
	}
	out := make([]AdminUser, len(rows))
	for i, r := range rows {
		out[i] = AdminUser{
			ID: r.ID, FullName: r.FullName, Phone: r.Phone.String, Email: r.Email.String,
			Status: r.Status, Roles: toAuthRoles(byUser[r.ID]), CreatedAt: r.CreatedAt.Time,
		}
	}
	return out, more, nil
}

// SetUserStatus disables or re-enables a user. A disabled user can't log in
// or refresh; an access token already issued runs out within 15 minutes.
func (s *Service) SetUserStatus(ctx context.Context, id uuid.UUID, status string) error {
	if status != "active" && status != "disabled" {
		return errBadStatus
	}
	n, err := s.q.SetUserStatus(ctx, identitydb.SetUserStatusParams{ID: id, Status: status})
	if err != nil {
		return err
	}
	if n == 0 {
		return newErr(http.StatusNotFound, "not_found", "no such user")
	}
	return nil
}
