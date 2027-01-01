package identity

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"net/http"
	"slices"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/kaushik199501/food-delivery-app/backend/internal/identity/identitydb"
	"github.com/kaushik199501/food-delivery-app/backend/internal/platform/auth"
	"github.com/kaushik199501/food-delivery-app/backend/internal/platform/httpx"
)

// Restaurant teams (#44). An owner invites managers and kitchen staff to one
// or more of their outlets by sending a link. The link works once, for the
// invited email address only. Owners can't be added or removed here: that
// goes through our own team.

const (
	inviteTTL       = 7 * 24 * time.Hour
	invitesPerDay   = 50
	inviteTriesHour = 30 // per visitor, on the public look and accept endpoints
)

var (
	errInviteGone  = newErr(http.StatusNotFound, "invite_gone", "this invitation has expired or was already used; ask for a new one")
	errInviteLogin = newErr(http.StatusForbidden, "invite_password", "that isn't the password for this account")
	errNotOwner    = newErr(http.StatusForbidden, "forbidden", "you can only do this for your own outlets")
	errOwnerRole   = newErr(http.StatusConflict, "owner_role", "an owner's access can't be changed here")
)

// TeamRole is what somebody does at one outlet.
type TeamRole struct {
	RestaurantID uuid.UUID `json:"restaurant_id"`
	Role         string    `json:"role"`
}

// TeamMember is one person who works at the caller's outlets.
type TeamMember struct {
	ID          uuid.UUID  `json:"id"`
	Email       string     `json:"email"`
	FullName    string     `json:"full_name"`
	Status      string     `json:"status"`
	TOTPEnabled bool       `json:"totp_enabled"` // false until they have logged in once
	Roles       []TeamRole `json:"roles"`
}

// TeamInvite is an invitation nobody has used yet.
type TeamInvite struct {
	ID            uuid.UUID   `json:"id"`
	Email         string      `json:"email"`
	Role          string      `json:"role"`
	RestaurantIDs []uuid.UUID `json:"restaurant_ids"`
	ExpiresAt     time.Time   `json:"expires_at"`
}

// Team is everyone at the caller's outlets.
type Team struct {
	Members []TeamMember `json:"members"`
	Invites []TeamInvite `json:"invites"`
}

// Team lists who works at the outlets the caller owns.
func (s *Service) Team(ctx context.Context, c *auth.Claims) (*Team, error) {
	mine := c.Outlets(auth.RoleRestaurantOwner)
	rows, err := s.q.TeamMembers(ctx, mine)
	if err != nil {
		return nil, err
	}
	open, err := s.q.OpenTeamInvites(ctx, identitydb.OpenTeamInvitesParams{RestaurantIds: mine, Now: pgtype.Timestamptz{Time: s.now(), Valid: true}})
	if err != nil {
		return nil, err
	}
	out := &Team{Members: []TeamMember{}, Invites: []TeamInvite{}}
	for _, r := range rows { // sorted by person
		if n := len(out.Members); n == 0 || out.Members[n-1].ID != r.ID {
			out.Members = append(out.Members, TeamMember{ID: r.ID, Email: r.Email, FullName: r.FullName, Status: r.Status, TOTPEnabled: r.TotpEnabled})
		}
		m := &out.Members[len(out.Members)-1]
		m.Roles = append(m.Roles, TeamRole{RestaurantID: r.ScopeID.UUID, Role: r.Role})
	}
	for _, i := range open {
		out.Invites = append(out.Invites, inviteView(i))
	}
	return out, nil
}

func inviteView(i identitydb.IdentityTeamInvite) TeamInvite {
	return TeamInvite{ID: i.ID, Email: i.Email, Role: i.Role, RestaurantIDs: i.RestaurantIds, ExpiresAt: i.ExpiresAt.Time}
}

func teamRole(role string) bool {
	return role == auth.RoleRestaurantManager || role == auth.RoleRestaurantStaff
}

// owned checks every id is an outlet the caller owns, and drops repeats.
func owned(c *auth.Claims, ids []uuid.UUID) ([]uuid.UUID, error) {
	mine := c.Outlets(auth.RoleRestaurantOwner)
	out := []uuid.UUID{}
	for _, id := range ids {
		if !slices.Contains(mine, id) {
			return nil, errNotOwner
		}
		if !slices.Contains(out, id) {
			out = append(out, id)
		}
	}
	return out, nil
}

// NewInvite is what an owner fills in.
type NewInvite struct {
	Email         string      `json:"email"`
	Role          string      `json:"role"`
	RestaurantIDs []uuid.UUID `json:"restaurant_ids"`
}

// SentInvite carries the token once. The dashboard puts it in the link the
// owner sends; we keep only its hash.
type SentInvite struct {
	Invite TeamInvite `json:"invite"`
	Token  string     `json:"token"`
}

// Invite makes an invitation link for one email address.
func (s *Service) Invite(ctx context.Context, c *auth.Claims, in NewInvite) (*SentInvite, error) {
	email, err := NormalizeEmail(in.Email)
	if err != nil {
		return nil, invalid(err.Error())
	}
	if !teamRole(in.Role) {
		return nil, invalid("pick manager or kitchen")
	}
	outlets, err := owned(c, in.RestaurantIDs)
	if err != nil {
		return nil, err
	}
	if len(outlets) == 0 || len(outlets) > 50 {
		return nil, invalid("pick at least one outlet")
	}
	me, err := c.UserID()
	if err != nil {
		return nil, errInvalidToken
	}
	n, err := s.q.CountTeamInvitesSince(ctx, identitydb.CountTeamInvitesSinceParams{InvitedBy: me, Since: pgtype.Timestamptz{Time: s.now().Add(-24 * time.Hour), Valid: true}})
	if err != nil {
		return nil, err
	}
	if n >= invitesPerDay {
		return nil, errRateLimited
	}
	raw := make([]byte, 32)
	if _, err := rand.Read(raw); err != nil {
		return nil, err
	}
	token := base64.RawURLEncoding.EncodeToString(raw)
	var row identitydb.IdentityTeamInvite
	err = pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		q := s.q.WithTx(tx)
		if err := q.ReplaceTeamInvites(ctx, identitydb.ReplaceTeamInvitesParams{InvitedBy: me, Email: email}); err != nil {
			return err
		}
		row, err = q.InsertTeamInvite(ctx, identitydb.InsertTeamInviteParams{Email: email, Role: in.Role, RestaurantIds: outlets,
			InvitedBy: me, TokenHash: inviteHash(token), ExpiresAt: pgtype.Timestamptz{Time: s.now().Add(inviteTTL), Valid: true}})
		return err
	})
	if err != nil {
		return nil, err
	}
	return &SentInvite{Invite: inviteView(row), Token: token}, nil
}

func inviteHash(token string) []byte {
	h := sha256.Sum256([]byte(token))
	return h[:]
}

// CancelInvite takes an unused invitation back.
func (s *Service) CancelInvite(ctx context.Context, c *auth.Claims, id uuid.UUID) error {
	n, err := s.q.CancelTeamInvite(ctx, identitydb.CancelTeamInviteParams{ID: id, RestaurantIds: c.Outlets(auth.RoleRestaurantOwner)})
	if err == nil && n == 0 {
		return errInviteGone
	}
	return err
}

// SetTeamRoles replaces what somebody does at the caller's outlets. Outlets
// not listed are taken away; their work at other people's restaurants isn't
// touched. A token they already hold runs out within 15 minutes.
func (s *Service) SetTeamRoles(ctx context.Context, c *auth.Claims, userID uuid.UUID, roles []TeamRole) error {
	mine := c.Outlets(auth.RoleRestaurantOwner)
	seen := []uuid.UUID{}
	for _, r := range roles {
		if !teamRole(r.Role) || slices.Contains(seen, r.RestaurantID) {
			return invalid("one role, manager or kitchen, for each outlet")
		}
		if !slices.Contains(mine, r.RestaurantID) {
			return errNotOwner
		}
		seen = append(seen, r.RestaurantID)
	}
	return pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		q := s.q.WithTx(tx)
		owns, err := q.OwnersAmong(ctx, identitydb.OwnersAmongParams{UserID: userID, RestaurantIds: mine})
		if err != nil {
			return err
		}
		if len(owns) > 0 {
			return errOwnerRole
		}
		// Only people already on the team: everyone else has to accept an invite.
		n, err := q.RemoveTeamRoles(ctx, identitydb.RemoveTeamRolesParams{UserID: userID, RestaurantIds: mine})
		if err != nil {
			return err
		}
		if n == 0 {
			return newErr(http.StatusNotFound, "not_found", "nobody like that on your team")
		}
		for _, r := range roles {
			if err := q.AddRole(ctx, identitydb.AddRoleParams{UserID: userID, Role: r.Role, ScopeID: uuid.NullUUID{UUID: r.RestaurantID, Valid: true}}); err != nil {
				return err
			}
		}
		return nil
	})
}

// InviteLook is what the invited person sees before accepting.
type InviteLook struct {
	Email         string      `json:"email"`
	Role          string      `json:"role"`
	RestaurantIDs []uuid.UUID `json:"restaurant_ids"`
	Inviter       string      `json:"inviter"`
	HasAccount    bool        `json:"has_account"`
}

func (s *Service) inviteTry(ctx context.Context, ip string) error {
	over, err := s.lim.hit(ctx, "identity:invite-ip:"+ip, inviteTriesHour, time.Hour)
	if err == nil && over {
		return errRateLimited
	}
	return err
}

// LookInvite reads an invitation by its token.
func (s *Service) LookInvite(ctx context.Context, token, ip string) (*InviteLook, error) {
	if err := s.inviteTry(ctx, ip); err != nil {
		return nil, err
	}
	i, err := s.q.TeamInviteByToken(ctx, inviteHash(token))
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, errInviteGone
	}
	if err != nil {
		return nil, err
	}
	if i.AcceptedAt.Valid || i.CancelledAt.Valid || !i.ExpiresAt.Time.After(s.now()) {
		return nil, errInviteGone
	}
	return &InviteLook{Email: i.Email, Role: i.Role, RestaurantIDs: i.RestaurantIds, Inviter: i.Inviter, HasAccount: i.HasAccount}, nil
}

// InviteAccept is the invited person's form. Somebody who already has a
// restaurant login only gives their password.
type InviteAccept struct {
	Token       string `json:"token"`
	Password    string `json:"password"`
	FullName    string `json:"full_name"`
	DateOfBirth string `json:"date_of_birth"`
}

// AcceptInvite gives the invited email address its role, creating the account
// if there is none. It logs nobody in: that still takes the password and the
// authenticator app.
func (s *Service) AcceptInvite(ctx context.Context, in InviteAccept, ip string) error {
	look, err := s.LookInvite(ctx, in.Token, ip)
	if err != nil {
		return err
	}
	if look.HasAccount {
		return s.useInvite(ctx, in.Token, func(q *identitydb.Queries, email string) (uuid.UUID, error) {
			u, err := q.GetStaffByEmail(ctx, pgtype.Text{String: email, Valid: true})
			if err != nil {
				return uuid.Nil, err
			}
			if u.Status != "active" || !u.PasswordHash.Valid || !CheckPassword(u.PasswordHash.String, in.Password) {
				return uuid.Nil, errInviteLogin
			}
			return u.ID, nil
		})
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
	return s.useInvite(ctx, in.Token, func(q *identitydb.Queries, email string) (uuid.UUID, error) {
		id, err := q.CreatePartnerUser(ctx, identitydb.CreatePartnerUserParams{
			Email: pgtype.Text{String: email, Valid: true}, PasswordHash: pgtype.Text{String: hash, Valid: true},
			FullName: name, DateOfBirth: pgtype.Date{Time: dob, Valid: true},
		})
		if isUniqueViolation(err) {
			return id, errEmailTaken
		}
		return id, err
	})
}

// useInvite spends the invitation and gives the role, or does neither.
func (s *Service) useInvite(ctx context.Context, token string, who func(*identitydb.Queries, string) (uuid.UUID, error)) error {
	return pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		q := s.q.WithTx(tx)
		i, err := q.AcceptTeamInvite(ctx, identitydb.AcceptTeamInviteParams{TokenHash: inviteHash(token), Now: pgtype.Timestamptz{Time: s.now(), Valid: true}})
		if errors.Is(err, pgx.ErrNoRows) || (err == nil && len(i.RestaurantIds) == 0) {
			return errInviteGone
		}
		if err != nil {
			return err
		}
		id, err := who(q, i.Email)
		if err != nil {
			return err
		}
		// A new invite can turn a cook into a manager, or back; it never touches an owner.
		owns, err := q.OwnersAmong(ctx, identitydb.OwnersAmongParams{UserID: id, RestaurantIds: i.RestaurantIds})
		if err != nil {
			return err
		}
		if _, err := q.RemoveTeamRoles(ctx, identitydb.RemoveTeamRolesParams{UserID: id, RestaurantIds: i.RestaurantIds}); err != nil {
			return err
		}
		for _, rid := range i.RestaurantIds {
			if slices.ContainsFunc(owns, func(o uuid.NullUUID) bool { return o.UUID == rid }) {
				continue
			}
			if err := q.AddRole(ctx, identitydb.AddRoleParams{UserID: id, Role: i.Role, ScopeID: uuid.NullUUID{UUID: rid, Valid: true}}); err != nil {
				return err
			}
		}
		return nil
	})
}

// ---------- HTTP ----------

func (h *Handler) team(w http.ResponseWriter, r *http.Request) {
	c, _ := auth.FromContext(r.Context())
	out, err := h.svc.Team(r.Context(), c)
	if err != nil {
		h.fail(w, err)
		return
	}
	httpx.JSON(w, http.StatusOK, out)
}

func (h *Handler) invite(w http.ResponseWriter, r *http.Request) {
	var in NewInvite
	if !decode(w, r, &in) {
		return
	}
	c, _ := auth.FromContext(r.Context())
	out, err := h.svc.Invite(r.Context(), c, in)
	if err != nil {
		h.fail(w, err)
		return
	}
	w.Header().Set("Cache-Control", "no-store") // carries the link's token
	httpx.JSON(w, http.StatusCreated, out)
}

func (h *Handler) cancelInvite(w http.ResponseWriter, r *http.Request) {
	id, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		httpx.Fail(w, http.StatusBadRequest, "invalid_request", "id must be a UUID")
		return
	}
	c, _ := auth.FromContext(r.Context())
	if err := h.svc.CancelInvite(r.Context(), c, id); err != nil {
		h.fail(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (h *Handler) setTeamRoles(w http.ResponseWriter, r *http.Request) {
	id, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		httpx.Fail(w, http.StatusBadRequest, "invalid_request", "id must be a UUID")
		return
	}
	var b struct {
		Roles []TeamRole `json:"roles"`
	}
	if !decode(w, r, &b) {
		return
	}
	c, _ := auth.FromContext(r.Context())
	if err := h.svc.SetTeamRoles(r.Context(), c, id, b.Roles); err != nil {
		h.fail(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (h *Handler) lookInvite(w http.ResponseWriter, r *http.Request) {
	var b struct {
		Token string `json:"token"`
	}
	if !decode(w, r, &b) {
		return
	}
	out, err := h.svc.LookInvite(r.Context(), b.Token, clientIP(r))
	if err != nil {
		h.fail(w, err)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	httpx.JSON(w, http.StatusOK, out)
}

func (h *Handler) acceptInvite(w http.ResponseWriter, r *http.Request) {
	var b InviteAccept
	if !decode(w, r, &b) {
		return
	}
	if err := h.svc.AcceptInvite(r.Context(), b, clientIP(r)); err != nil {
		h.fail(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
