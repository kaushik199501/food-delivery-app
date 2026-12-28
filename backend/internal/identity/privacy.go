package identity

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/kaushik199501/food-delivery-app/backend/internal/platform/auth"
	"github.com/kaushik199501/food-delivery-app/backend/internal/platform/privacy"
)

// ---------- Account deletion and data download (#31, DPDP Act) ----------

// Standing is what orders knows about a customer that can stop a deletion.
type Standing struct {
	OpenOrders  int   `json:"open_orders"`
	WalletPaise int64 `json:"wallet_paise"`
}

// OrdersClient asks the orders service about a customer.
type OrdersClient interface {
	Standing(ctx context.Context, customerID uuid.UUID) (Standing, error)
}

// SetOrders connects account deletion to the orders service.
func (s *Service) SetOrders(o OrdersClient) { s.orders = o }

var (
	errOpenOrders   = newErr(http.StatusConflict, "open_orders", "you have an order on its way; you can delete your account once it's delivered")
	errNotSelfServe = newErr(http.StatusConflict, "not_self_serve", "riders and partners: please ask support to close your account")
	errNoOrders     = errors.New("identity: orders service not connected")
)

func errWallet(paise int64) error {
	return newErr(http.StatusConflict, "wallet_balance",
		fmt.Sprintf("you have ₹%.2f in your wallet; use it first or confirm that you give it up", float64(paise)/100))
}

// Deletion is what the customer saw and agreed to.
type Deletion struct {
	// GiveUpWalletPaise must equal the wallet balance when there is one.
	GiveUpWalletPaise int64 `json:"give_up_wallet_paise"`
}

// DeleteAccount erases a customer's account (#31). Identity forgets the
// person at once; the other services erase their part within a minute
// (privacy.RunErasures). Orders, payments and the ledger keep the money
// records the law requires, with no name, phone or address attached.
func (s *Service) DeleteAccount(ctx context.Context, c *auth.Claims, d Deletion) error {
	id, err := c.UserID()
	if err != nil {
		return errInvalidToken
	}
	if slices.ContainsFunc(c.Roles, func(r auth.Role) bool { return r.Name != auth.RoleCustomer }) {
		return errNotSelfServe
	}
	if s.orders == nil {
		return errNoOrders
	}
	st, err := s.orders.Standing(ctx, id)
	if err != nil {
		return err
	}
	if st.OpenOrders > 0 {
		return errOpenOrders
	}
	if st.WalletPaise > 0 && d.GiveUpWalletPaise != st.WalletPaise {
		return errWallet(st.WalletPaise)
	}
	return pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		q := s.q.WithTx(tx)
		n, err := q.EraseUser(ctx, id)
		if err != nil || n == 0 {
			return err // already deleted: nothing to do
		}
		for _, f := range []func(context.Context, uuid.UUID) error{q.DeleteAddressesOf, q.DeleteRolesOf, q.DeleteRefreshTokensOf} {
			if err := f(ctx, id); err != nil {
				return err
			}
		}
		if _, err := tx.Exec(ctx, `INSERT INTO privacy.erasures (user_id, wallet_paise) VALUES ($1, $2)`, id, st.WalletPaise); err != nil {
			return err
		}
		_, err = tx.Exec(ctx, `INSERT INTO privacy.erasure_steps (user_id, service) VALUES ($1, 'identity')`, id)
		return err
	})
}

// MyData is identity's part of "Download my data".
type MyData struct {
	Profile struct {
		ID          uuid.UUID `json:"id"`
		FullName    string    `json:"full_name"`
		Phone       string    `json:"phone,omitempty"`
		Email       string    `json:"email,omitempty"`
		DateOfBirth string    `json:"date_of_birth,omitempty"`
		CreatedAt   time.Time `json:"created_at"`
	} `json:"profile"`
	Roles     []auth.Role       `json:"roles"`
	Addresses []Address         `json:"addresses"`
	Consents  []privacy.Consent `json:"consents"`
}

// MyData collects what identity holds about the caller.
func (s *Service) MyData(ctx context.Context, c *auth.Claims) (*MyData, error) {
	id, err := c.UserID()
	if err != nil {
		return nil, errInvalidToken
	}
	u, err := s.q.UserProfile(ctx, id)
	if err != nil {
		return nil, err
	}
	if u.Status == "deleted" { // its access token can outlive the account by up to 15 minutes
		return nil, errInvalidToken
	}
	out := &MyData{Roles: c.Roles}
	out.Profile.ID, out.Profile.FullName, out.Profile.CreatedAt = u.ID, u.FullName, u.CreatedAt.Time
	out.Profile.Phone, out.Profile.Email = u.Phone.String, u.Email.String
	if u.DateOfBirth.Valid {
		out.Profile.DateOfBirth = u.DateOfBirth.Time.Format(time.DateOnly)
	}
	if slices.ContainsFunc(c.Roles, func(r auth.Role) bool { return r.Name == auth.RoleCustomer }) {
		if out.Addresses, err = s.Addresses(ctx, id); err != nil {
			return nil, err
		}
	}
	if out.Addresses == nil {
		out.Addresses = []Address{}
	}
	if out.Consents, err = privacy.History(ctx, s.pool, id); err != nil {
		return nil, err
	}
	if out.Consents == nil {
		out.Consents = []privacy.Consent{}
	}
	return out, nil
}

// ---------- Breach log (#31, admins) ----------

// Breach is one personal-data breach and what was done about it.
type Breach struct {
	ID               uuid.UUID  `json:"id"`
	Title            string     `json:"title"`
	Description      string     `json:"description"`
	DataKinds        []string   `json:"data_kinds"`
	PeopleAffected   int        `json:"people_affected"`
	DetectedAt       time.Time  `json:"detected_at"`
	BoardNotifiedAt  *time.Time `json:"board_notified_at"`
	PeopleNotifiedAt *time.Time `json:"people_notified_at"`
	Actions          string     `json:"actions"`
	Status           string     `json:"status"`
	CreatedBy        uuid.UUID  `json:"created_by"`
	CreatedAt        time.Time  `json:"created_at"`
	UpdatedAt        time.Time  `json:"updated_at"`
}

// BreachInput is the admin form.
type BreachInput struct {
	Title            string     `json:"title"`
	Description      string     `json:"description"`
	DataKinds        []string   `json:"data_kinds"`
	PeopleAffected   int        `json:"people_affected"`
	DetectedAt       time.Time  `json:"detected_at"`
	BoardNotifiedAt  *time.Time `json:"board_notified_at"`
	PeopleNotifiedAt *time.Time `json:"people_notified_at"`
	Actions          string     `json:"actions"`
	Status           string     `json:"status"`
}

// BreachDataKinds are the kinds of personal data the form offers.
var BreachDataKinds = []string{"names", "phone_numbers", "emails", "addresses", "locations", "orders", "payments", "kyc_documents", "bank_details", "messages", "passwords"}

func (s *Service) cleanBreach(in *BreachInput) error {
	in.Title, in.Description, in.Actions = strings.TrimSpace(in.Title), strings.TrimSpace(in.Description), strings.TrimSpace(in.Actions)
	if in.Status == "" {
		in.Status = "open"
	}
	now := s.now()
	switch {
	case len([]rune(in.Title)) < 3 || len([]rune(in.Title)) > 200:
		return invalid("title must be 3 to 200 characters")
	case len(in.Description) > 5000 || len(in.Actions) > 5000:
		return invalid("description and actions can be up to 5000 characters")
	case in.PeopleAffected < 0:
		return invalid("people affected can't be negative")
	case in.DetectedAt.IsZero() || in.DetectedAt.After(now.Add(time.Minute)):
		return invalid("say when the breach was found (not in the future)")
	case in.Status != "open" && in.Status != "closed":
		return invalid("status must be open or closed")
	case in.BoardNotifiedAt != nil && in.BoardNotifiedAt.After(now.Add(time.Minute)),
		in.PeopleNotifiedAt != nil && in.PeopleNotifiedAt.After(now.Add(time.Minute)):
		return invalid("notification times can't be in the future")
	}
	if in.DataKinds == nil {
		in.DataKinds = []string{}
	}
	for _, k := range in.DataKinds {
		if !slices.Contains(BreachDataKinds, k) {
			return invalid("unknown kind of data: " + k)
		}
	}
	return nil
}

const breachCols = `id, title, description, data_kinds, people_affected, detected_at, board_notified_at, people_notified_at, actions, status, created_by, created_at, updated_at`

// Breaches lists the breach log, newest first.
func (s *Service) Breaches(ctx context.Context) ([]Breach, error) {
	rows, err := s.pool.Query(ctx, `SELECT `+breachCols+` FROM privacy.breaches ORDER BY detected_at DESC LIMIT 500`)
	if err != nil {
		return nil, err
	}
	out, err := pgx.CollectRows(rows, pgx.RowToStructByPos[Breach])
	if out == nil {
		out = []Breach{}
	}
	return out, err
}

// SaveBreach adds a breach (id nil) or updates one.
func (s *Service) SaveBreach(ctx context.Context, id *uuid.UUID, in BreachInput, by uuid.UUID) (*Breach, error) {
	if err := s.cleanBreach(&in); err != nil {
		return nil, err
	}
	var rows pgx.Rows
	var err error
	if id == nil {
		rows, err = s.pool.Query(ctx, `INSERT INTO privacy.breaches (title, description, data_kinds, people_affected, detected_at,
			board_notified_at, people_notified_at, actions, status, created_by) VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10)
			RETURNING `+breachCols, in.Title, in.Description, in.DataKinds, in.PeopleAffected, in.DetectedAt,
			in.BoardNotifiedAt, in.PeopleNotifiedAt, in.Actions, in.Status, by)
	} else {
		rows, err = s.pool.Query(ctx, `UPDATE privacy.breaches SET title = $2, description = $3, data_kinds = $4, people_affected = $5,
			detected_at = $6, board_notified_at = $7, people_notified_at = $8, actions = $9, status = $10, updated_at = now()
			WHERE id = $1 RETURNING `+breachCols, *id, in.Title, in.Description, in.DataKinds, in.PeopleAffected, in.DetectedAt,
			in.BoardNotifiedAt, in.PeopleNotifiedAt, in.Actions, in.Status)
	}
	if err != nil {
		return nil, err
	}
	b, err := pgx.CollectExactlyOneRow(rows, pgx.RowToStructByPos[Breach])
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, newErr(http.StatusNotFound, "not_found", "no such breach")
	}
	return &b, err
}

// ---------- orders client ----------

// HTTPOrders calls the orders service's internal API.
type HTTPOrders struct {
	BaseURL     string
	InternalKey string
	Client      *http.Client
}

// Standing implements OrdersClient.
func (o *HTTPOrders) Standing(ctx context.Context, customerID uuid.UUID) (Standing, error) {
	var st Standing
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, o.BaseURL+"/internal/v1/customers/"+customerID.String()+"/standing", nil)
	if err != nil {
		return st, err
	}
	req.Header.Set(auth.InternalKeyHeader, o.InternalKey)
	hc := o.Client
	if hc == nil {
		hc = &http.Client{Timeout: 5 * time.Second}
	}
	res, err := hc.Do(req)
	if err != nil {
		return st, err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return st, fmt.Errorf("orders standing: HTTP %d", res.StatusCode)
	}
	return st, json.NewDecoder(res.Body).Decode(&st)
}
