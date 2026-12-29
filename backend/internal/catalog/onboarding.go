package catalog

import (
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/kaushik199501/food-delivery-app/backend/internal/catalog/catalogdb"
	"github.com/kaushik199501/food-delivery-app/backend/internal/platform/blob"
	"github.com/kaushik199501/food-delivery-app/backend/internal/platform/httpx"
	"github.com/kaushik199501/food-delivery-app/backend/internal/platform/seal"
)

// Restaurant onboarding (#18): a partner fills in one application (outlet,
// legal IDs, bank, documents), accepts the agreement and submits it. An admin
// approves it, asks for changes or rejects it. Approval creates the
// restaurant (closed to orders until it has a menu) and makes the applicant
// its owner.

// The agreement partners accept. Bump the version when the text changes.
const (
	ContractVersion = "2027-01-draft"
	CommissionBps   = 2000 // 20%, the ledger's default (ledger.Rules)
	MaxDocumentSize = 5 << 20
)

//go:embed contract.md
var contractText string

// Contract is the agreement shown before submitting.
type Contract struct {
	Version       string `json:"version"`
	CommissionBps int    `json:"commission_bps"`
	Text          string `json:"text"`
}

// CurrentContract returns the agreement in force.
func CurrentContract() Contract {
	pct := fmt.Sprintf("%g", float64(CommissionBps)/100)
	return Contract{Version: ContractVersion, CommissionBps: CommissionBps, Text: strings.ReplaceAll(contractText, "{{commission}}", pct)}
}

// Document kinds an application can carry.
var documentKinds = map[string]bool{
	"fssai_licence":    true,
	"pan_card":         true,
	"cancelled_cheque": true,
	"gst_certificate":  true,
	"shop_photo":       true,
}

var documentTypes = map[string]string{
	"application/pdf": ".pdf",
	"image/jpeg":      ".jpg",
	"image/png":       ".png",
	"image/webp":      ".webp",
}

// Application statuses.
const (
	AppDraft            = "draft"
	AppSubmitted        = "submitted"
	AppChangesRequested = "changes_requested"
	AppApproved         = "approved"
	AppRejected         = "rejected"
)

// Document is one uploaded file.
type Document struct {
	Type       string    `json:"type"`
	Size       int       `json:"size"`
	Name       string    `json:"name"`
	UploadedAt time.Time `json:"uploaded_at"`
}

// storedDocument keeps the storage key, which is never sent to browsers.
type storedDocument struct {
	Document
	Key string `json:"key"`
}

// Application is the partner's form as the dashboard and admin see it.
type Application struct {
	ID                 uuid.UUID           `json:"id"`
	Status             string              `json:"status"`
	OutletName         string              `json:"outlet_name"`
	ContactPhone       string              `json:"contact_phone"`
	Address            string              `json:"address"`
	Area               string              `json:"area"`
	Location           *geoPoint           `json:"location"`
	Cuisines           []string            `json:"cuisines"`
	AvgCostForTwoPaise int64               `json:"avg_cost_for_two_paise"`
	IsPureVeg          bool                `json:"is_pure_veg"`
	FssaiNumber        string              `json:"fssai_number"`
	Gstin              string              `json:"gstin"`
	Pan                string              `json:"pan"`
	LegalName          string              `json:"legal_name"`
	BankHolderName     string              `json:"bank_holder_name"`
	BankAccountLast4   string              `json:"bank_account_last4"`
	BankIfsc           string              `json:"bank_ifsc"`
	Documents          map[string]Document `json:"documents"`
	Checks             map[string]Check    `json:"checks"`
	ContractVersion    string              `json:"contract_version"`
	CommissionBps      *int32              `json:"commission_bps"`
	AcceptedAt         *time.Time          `json:"accepted_at"`
	SubmittedAt        *time.Time          `json:"submitted_at"`
	ReviewedAt         *time.Time          `json:"reviewed_at"`
	DecisionReason     string              `json:"decision_reason"`
	RestaurantID       *uuid.UUID          `json:"restaurant_id"`
	// Missing lists what still has to be filled in before submitting.
	Missing []string `json:"missing"`
	// Warnings are for the reviewer, e.g. bank name differs from PAN name.
	Warnings []string `json:"warnings"`
	// Editable is true while the partner may change the form.
	Editable bool `json:"editable"`
	// OwnerAccess: after approval, whether the partner can open the restaurant.
	OwnerAccess bool `json:"owner_access"`

	userID uuid.UUID
	docs   map[string]storedDocument
}

type geoPoint struct {
	Lat float64 `json:"lat"`
	Lng float64 `json:"lng"`
}

// ApplicationInput is the form body. BankAccountNumber is write-only; empty
// keeps the number already saved.
type ApplicationInput struct {
	OutletName         string    `json:"outlet_name"`
	ContactPhone       string    `json:"contact_phone"`
	Address            string    `json:"address"`
	Area               string    `json:"area"`
	Location           *geoPoint `json:"location"`
	Cuisines           []string  `json:"cuisines"`
	AvgCostForTwoPaise int64     `json:"avg_cost_for_two_paise"`
	IsPureVeg          bool      `json:"is_pure_veg"`
	FssaiNumber        string    `json:"fssai_number"`
	Gstin              string    `json:"gstin"`
	Pan                string    `json:"pan"`
	LegalName          string    `json:"legal_name"`
	BankHolderName     string    `json:"bank_holder_name"`
	BankAccountNumber  string    `json:"bank_account_number"`
	BankIfsc           string    `json:"bank_ifsc"`
}

// FieldErrors maps a form field to a problem code the dashboard explains.
type FieldErrors map[string]string

func (f FieldErrors) Error() string { return fmt.Sprintf("catalog: %d form problems", len(f)) }

// ApplicationSummary is a row in the admin queue.
type ApplicationSummary struct {
	ID          uuid.UUID  `json:"id"`
	Status      string     `json:"status"`
	OutletName  string     `json:"outlet_name"`
	Area        string     `json:"area"`
	LegalName   string     `json:"legal_name"`
	SubmittedAt *time.Time `json:"submitted_at"`
	ReviewedAt  *time.Time `json:"reviewed_at"`
}

// OwnerGranter gives a user owner access to a restaurant (identity service).
type OwnerGranter interface {
	GrantOwner(ctx context.Context, userID, restaurantID uuid.UUID) error
}

// ErrGrantPending: the restaurant was created but the owner's access could
// not be set yet. Approving again retries.
var ErrGrantPending = errors.New("catalog: owner access not granted yet")

// DB is a pool or a transaction (tests run in one).
type DB interface {
	catalogdb.DBTX
	Begin(ctx context.Context) (pgx.Tx, error)
}

// Onboarding runs applications.
type Onboarding struct {
	pool     DB
	q        *catalogdb.Queries
	catalog  *Service
	store    blob.Store
	box      *seal.Box
	verify   Verifier
	identity OwnerGranter
	log      *slog.Logger
}

// NewOnboarding wires onboarding. catalog supplies the zone check.
func NewOnboarding(pool DB, catalog *Service, store blob.Store, box *seal.Box, v Verifier, id OwnerGranter, log *slog.Logger) *Onboarding {
	return &Onboarding{pool: pool, q: catalogdb.New(pool), catalog: catalog, store: store, box: box, verify: v, identity: id, log: log}
}

func tsPtr(t pgtype.Timestamptz) *time.Time {
	if !t.Valid {
		return nil
	}
	v := t.Time
	return &v
}

func fromRow(r catalogdb.GetApplicationRow) (*Application, error) {
	a := &Application{
		ID: r.ID, Status: r.Status, OutletName: r.OutletName, ContactPhone: r.ContactPhone,
		Address: r.Address, Area: r.Area, Cuisines: r.Cuisines, AvgCostForTwoPaise: r.AvgCostForTwoPaise,
		IsPureVeg: r.IsPureVeg, FssaiNumber: r.FssaiNumber, Gstin: r.Gstin, Pan: r.Pan, LegalName: r.LegalName,
		BankHolderName: r.BankHolderName, BankAccountLast4: r.BankAccountLast4, BankIfsc: r.BankIfsc,
		ContractVersion: r.ContractVersion, AcceptedAt: tsPtr(r.AcceptedAt), SubmittedAt: tsPtr(r.SubmittedAt),
		ReviewedAt: tsPtr(r.ReviewedAt), DecisionReason: r.DecisionReason,
		Editable: r.Status == AppDraft || r.Status == AppChangesRequested,
		userID:   r.UserID, OwnerAccess: r.RoleGranted,
		Documents: map[string]Document{}, Checks: map[string]Check{}, docs: map[string]storedDocument{},
	}
	if a.Cuisines == nil {
		a.Cuisines = []string{}
	}
	if r.HasLocation {
		a.Location = &geoPoint{Lat: r.Lat, Lng: r.Lng}
	}
	if r.CommissionBps.Valid {
		v := r.CommissionBps.Int32
		a.CommissionBps = &v
	}
	if r.RestaurantID.Valid {
		v := uuid.UUID(r.RestaurantID.Bytes)
		a.RestaurantID = &v
	}
	if err := json.Unmarshal(r.Documents, &a.docs); err != nil {
		return nil, err
	}
	for k, d := range a.docs {
		a.Documents[k] = d.Document
	}
	if err := json.Unmarshal(r.Checks, &a.Checks); err != nil {
		return nil, err
	}
	a.Missing = missing(a, len(r.BankAccountEnc) > 0)
	a.Warnings = warnings(a)
	return a, nil
}

// missing lists required parts not filled in yet, in form order.
func missing(a *Application, hasAccount bool) []string {
	out := []string{}
	add := func(cond bool, field string) {
		if cond {
			out = append(out, field)
		}
	}
	add(a.OutletName == "", "outlet_name")
	add(a.ContactPhone == "", "contact_phone")
	add(a.Address == "", "address")
	add(a.Area == "", "area")
	add(a.Location == nil, "location")
	add(len(a.Cuisines) == 0, "cuisines")
	add(a.AvgCostForTwoPaise <= 0, "avg_cost_for_two_paise")
	add(a.FssaiNumber == "", "fssai_number")
	add(a.Pan == "", "pan")
	add(a.LegalName == "", "legal_name")
	add(a.BankHolderName == "", "bank_holder_name")
	add(!hasAccount, "bank_account_number")
	add(a.BankIfsc == "", "bank_ifsc")
	for _, k := range []string{"fssai_licence", "pan_card", "cancelled_cheque"} {
		_, ok := a.Documents[k]
		add(!ok, "doc_"+k)
	}
	if a.Gstin != "" {
		_, ok := a.Documents["gst_certificate"]
		add(!ok, "doc_gst_certificate")
	}
	return out
}

func warnings(a *Application) []string {
	out := []string{}
	if a.BankHolderName != "" && a.LegalName != "" && squashName(a.BankHolderName) != squashName(a.LegalName) {
		out = append(out, "bank_name_differs")
	}
	if a.Gstin == "" {
		out = append(out, "no_gstin")
	}
	for k, c := range a.Checks {
		if c.Status != "verified" {
			out = append(out, "check_failed_"+k)
		}
	}
	return out
}

var nonAlpha = regexp.MustCompile(`[^a-z]`)

// squashName compares names ignoring case, spaces, dots and titles.
func squashName(s string) string {
	s = strings.ToLower(s)
	for _, t := range []string{"mr.", "mrs.", "ms.", "m/s", "shri ", "smt. ", "smt "} {
		s = strings.ReplaceAll(s, t, "")
	}
	return nonAlpha.ReplaceAllString(s, "")
}

func textLen(s string, min, max int) bool {
	n := utf8.RuneCountInString(s)
	return n >= min && n <= max
}

// clean normalises the form and checks the format of everything filled in.
// Empty fields are allowed while it is a draft.
func clean(in ApplicationInput) (ApplicationInput, FieldErrors) {
	bad := FieldErrors{}
	in.OutletName = strings.TrimSpace(in.OutletName)
	in.Address = strings.TrimSpace(in.Address)
	in.Area = strings.TrimSpace(in.Area)
	in.LegalName = strings.TrimSpace(in.LegalName)
	in.BankHolderName = strings.TrimSpace(in.BankHolderName)
	in.FssaiNumber = compact(in.FssaiNumber)
	in.Gstin = compact(in.Gstin)
	in.Pan = compact(in.Pan)
	in.BankIfsc = compact(in.BankIfsc)
	in.BankAccountNumber = compact(in.BankAccountNumber)

	if in.OutletName != "" && !textLen(in.OutletName, 2, 80) {
		bad["outlet_name"] = "length"
	}
	if in.Address != "" && !textLen(in.Address, 10, 300) {
		bad["address"] = "length"
	}
	if in.Area != "" && !textLen(in.Area, 2, 60) {
		bad["area"] = "length"
	}
	for _, n := range []struct{ f, v string }{{"legal_name", in.LegalName}, {"bank_holder_name", in.BankHolderName}} {
		if n.v != "" && !textLen(n.v, 2, 100) {
			bad[n.f] = "length"
		}
	}
	if in.ContactPhone != "" {
		if p, ok := NormalizeMobile(in.ContactPhone); ok {
			in.ContactPhone = p
		} else {
			bad["contact_phone"] = "format"
		}
	}
	if in.Location != nil && (in.Location.Lat < 6 || in.Location.Lat > 38 || in.Location.Lng < 68 || in.Location.Lng > 98) {
		bad["location"] = "outside_india"
	}
	seen := map[string]bool{}
	cs := []string{}
	for _, c := range in.Cuisines {
		c = strings.ToLower(strings.TrimSpace(c)) // one spelling for chips, filters and search
		if c == "" || seen[strings.ToLower(c)] {
			continue
		}
		if !textLen(c, 2, 30) {
			bad["cuisines"] = "length"
		}
		seen[strings.ToLower(c)] = true
		cs = append(cs, c)
	}
	if len(cs) > 6 {
		bad["cuisines"] = "too_many"
	}
	in.Cuisines = cs
	if in.AvgCostForTwoPaise < 0 || in.AvgCostForTwoPaise > 10_000_00 {
		bad["avg_cost_for_two_paise"] = "range"
	}
	if in.FssaiNumber != "" && !ValidFSSAI(in.FssaiNumber) {
		bad["fssai_number"] = "format"
	}
	if in.Pan != "" && !ValidPAN(in.Pan) {
		bad["pan"] = "format"
	}
	if in.Gstin != "" {
		switch {
		case !ValidGSTIN(in.Gstin):
			bad["gstin"] = "format"
		case in.Pan != "" && !GSTINHasPAN(in.Gstin, in.Pan):
			bad["gstin"] = "pan_mismatch"
		}
	}
	if in.BankIfsc != "" && !ValidIFSC(in.BankIfsc) {
		bad["bank_ifsc"] = "format"
	}
	if in.BankAccountNumber != "" && !ValidAccount(in.BankAccountNumber) {
		bad["bank_account_number"] = "format"
	}
	return in, bad
}

// Mine returns the partner's application, creating an empty one first time.
func (o *Onboarding) Mine(ctx context.Context, userID uuid.UUID) (*Application, error) {
	r, err := o.q.GetApplicationByUser(ctx, userID)
	if errors.Is(err, pgx.ErrNoRows) {
		if _, err := o.q.CreateApplication(ctx, userID); err != nil {
			return nil, err
		}
		r, err = o.q.GetApplicationByUser(ctx, userID)
	}
	if err != nil {
		return nil, err
	}
	return fromRow(catalogdb.GetApplicationRow(r))
}

// Another starts an application for one more outlet once the last one is
// decided (#44). The legal and bank details carry over; the outlet's own
// details and the documents are asked for again.
func (o *Onboarding) Another(ctx context.Context, userID uuid.UUID) (*Application, error) {
	last, err := o.q.GetApplicationByUser(ctx, userID)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return nil, err
	}
	if err == nil && last.Status != AppApproved && last.Status != AppRejected {
		return o.Mine(ctx, userID) // one at a time
	}
	id, err := o.q.CreateApplication(ctx, userID)
	if err != nil {
		return nil, err
	}
	p := catalogdb.SaveApplicationParams{ID: id, Cuisines: []string{}, Gstin: last.Gstin, Pan: last.Pan, LegalName: last.LegalName,
		ContactPhone: last.ContactPhone, BankHolderName: last.BankHolderName, BankIfsc: last.BankIfsc}
	if len(last.BankAccountEnc) > 0 { // sealed to its application, so it is sealed again for this one
		account, err := o.box.Open(last.BankAccountEnc, last.ID[:])
		if err != nil {
			return nil, err
		}
		if p.BankAccountEnc, err = o.box.Seal(account, id[:]); err != nil {
			return nil, err
		}
		p.BankAccountLast4 = pgtype.Text{String: last.BankAccountLast4, Valid: true}
	}
	if _, err := o.q.SaveApplication(ctx, p); err != nil {
		return nil, err
	}
	return o.Mine(ctx, userID)
}

// Get returns one application (admin).
func (o *Onboarding) Get(ctx context.Context, id uuid.UUID) (*Application, error) {
	r, err := o.q.GetApplication(ctx, id)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	return fromRow(r)
}

var errLocked = fmt.Errorf("%w: the application is with our team and can't be changed now", ErrConflict)

// Save stores the form as typed so far.
func (o *Onboarding) Save(ctx context.Context, userID uuid.UUID, raw ApplicationInput) (*Application, error) {
	in, bad := clean(raw)
	if len(bad) > 0 {
		return nil, bad
	}
	a, err := o.Mine(ctx, userID)
	if err != nil {
		return nil, err
	}
	if !a.Editable {
		return nil, errLocked
	}
	p := catalogdb.SaveApplicationParams{
		ID: a.ID, OutletName: in.OutletName, ContactPhone: in.ContactPhone, Address: in.Address, Area: in.Area,
		Cuisines: in.Cuisines, AvgCostForTwoPaise: in.AvgCostForTwoPaise, IsPureVeg: in.IsPureVeg,
		FssaiNumber: in.FssaiNumber, Gstin: in.Gstin, Pan: in.Pan, LegalName: in.LegalName,
		BankHolderName: in.BankHolderName, BankIfsc: in.BankIfsc,
	}
	if in.Location != nil {
		p.Lat = pgtype.Float8{Float64: in.Location.Lat, Valid: true}
		p.Lng = pgtype.Float8{Float64: in.Location.Lng, Valid: true}
	}
	if in.BankAccountNumber != "" {
		enc, err := o.box.Seal([]byte(in.BankAccountNumber), a.ID[:])
		if err != nil {
			return nil, err
		}
		p.BankAccountEnc = enc
		p.BankAccountLast4 = pgtype.Text{String: in.BankAccountNumber[len(in.BankAccountNumber)-4:], Valid: true}
	}
	n, err := o.q.SaveApplication(ctx, p)
	if err != nil {
		return nil, err
	}
	if n == 0 {
		return nil, errLocked
	}
	return o.Mine(ctx, userID)
}

// PutDocument stores one document, replacing an earlier one of that kind.
func (o *Onboarding) PutDocument(ctx context.Context, userID uuid.UUID, kind, name string, data []byte) (*Application, error) {
	if !documentKinds[kind] {
		return nil, fmt.Errorf("%w: unknown document kind", ErrInvalid)
	}
	if len(data) == 0 || len(data) > MaxDocumentSize {
		return nil, FieldErrors{"doc_" + kind: "size"}
	}
	ct := http.DetectContentType(data)
	ext, ok := documentTypes[ct]
	if !ok {
		return nil, FieldErrors{"doc_" + kind: "type"}
	}
	a, err := o.Mine(ctx, userID)
	if err != nil {
		return nil, err
	}
	if !a.Editable {
		return nil, errLocked
	}
	key := fmt.Sprintf("applications/%s/%s-%s%s", a.ID, kind, uuid.NewString(), ext)
	if err := o.store.Put(ctx, key, ct, data); err != nil {
		return nil, err
	}
	old, hadOld := a.docs[kind]
	name = strings.TrimSpace(name)
	if r := []rune(name); len(r) > 100 {
		name = string(r[:100])
	}
	a.docs[kind] = storedDocument{Document: Document{Type: ct, Size: len(data), Name: name, UploadedAt: time.Now().UTC()}, Key: key}
	js, err := json.Marshal(a.docs)
	if err != nil {
		return nil, err
	}
	n, err := o.q.SetApplicationDocuments(ctx, catalogdb.SetApplicationDocumentsParams{ID: a.ID, Documents: js})
	if err != nil || n == 0 {
		_ = o.store.Delete(ctx, key)
		if err == nil {
			err = errLocked
		}
		return nil, err
	}
	if hadOld {
		if err := o.store.Delete(ctx, old.Key); err != nil {
			o.log.Warn("onboarding: old document not deleted", "key", old.Key, "err", err)
		}
	}
	return o.Mine(ctx, userID)
}

// DocumentFile returns a document's bytes and type.
func (o *Onboarding) DocumentFile(ctx context.Context, a *Application, kind string) ([]byte, Document, error) {
	d, ok := a.docs[kind]
	if !ok {
		return nil, Document{}, ErrNotFound
	}
	b, err := o.store.Get(ctx, d.Key)
	if errors.Is(err, blob.ErrNotFound) {
		return nil, Document{}, ErrNotFound
	}
	return b, d.Document, err
}

// Submit checks the form is complete, runs the verifications and sends it to
// the admin queue. The partner must accept the current agreement.
func (o *Onboarding) Submit(ctx context.Context, userID uuid.UUID, acceptedVersion, ip string) (*Application, error) {
	a, err := o.Mine(ctx, userID)
	if err != nil {
		return nil, err
	}
	if !a.Editable {
		return nil, errLocked
	}
	bad := FieldErrors{}
	for _, f := range a.Missing {
		bad[f] = "required"
	}
	if acceptedVersion != ContractVersion {
		bad["contract"] = "required"
	}
	if len(bad) > 0 {
		return nil, bad
	}
	if z, err := o.catalog.ZoneAt(ctx, a.Location.Lat, a.Location.Lng); err != nil {
		return nil, err
	} else if z.Status == ZoneOutside {
		return nil, FieldErrors{"location": "outside_area"}
	}

	r, err := o.q.GetApplication(ctx, a.ID)
	if err != nil {
		return nil, err
	}
	account, err := o.box.Open(r.BankAccountEnc, a.ID[:])
	if err != nil {
		return nil, err
	}
	checks := map[string]Check{
		"fssai": o.verify.FSSAI(ctx, a.FssaiNumber, a.OutletName),
		"pan":   o.verify.PAN(ctx, a.Pan, a.LegalName),
		"bank":  o.verify.Bank(ctx, string(account), a.BankIfsc, a.BankHolderName),
	}
	if a.Gstin != "" {
		checks["gstin"] = o.verify.GSTIN(ctx, a.Gstin, a.LegalName)
	}
	// A failed check goes back to the partner at once rather than to a
	// reviewer, with the field to fix.
	field := map[string]string{"fssai": "fssai_number", "pan": "pan", "bank": "bank_account_number", "gstin": "gstin"}
	for k, c := range checks {
		if c.Status != "verified" {
			bad[field[k]] = "not_verified"
		}
	}
	if len(bad) > 0 {
		return nil, bad
	}
	js, err := json.Marshal(checks)
	if err != nil {
		return nil, err
	}
	n, err := o.q.SubmitApplication(ctx, catalogdb.SubmitApplicationParams{
		ID: a.ID, Checks: js, ContractVersion: ContractVersion,
		CommissionBps: pgtype.Int4{Int32: CommissionBps, Valid: true}, AcceptedIp: ip,
	})
	if err != nil {
		return nil, err
	}
	if n == 0 {
		return nil, errLocked
	}
	return o.Mine(ctx, userID)
}

// Queue lists applications in one status, oldest submission first, with the
// count in every status for the tabs.
func (o *Onboarding) Queue(ctx context.Context, status string, p httpx.Page) ([]ApplicationSummary, bool, map[string]int64, error) {
	rows, err := o.q.ListApplications(ctx, catalogdb.ListApplicationsParams{Status: status, MaxResults: int32(p.Limit + 1), Skip: int32(p.Offset)})
	if err != nil {
		return nil, false, nil, err
	}
	rows, more := httpx.Trim(rows, p)
	out := make([]ApplicationSummary, len(rows))
	for i, r := range rows {
		out[i] = ApplicationSummary{ID: r.ID, Status: r.Status, OutletName: r.OutletName, Area: r.Area, LegalName: r.LegalName,
			SubmittedAt: tsPtr(r.SubmittedAt), ReviewedAt: tsPtr(r.ReviewedAt)}
	}
	counts := map[string]int64{AppDraft: 0, AppSubmitted: 0, AppChangesRequested: 0, AppApproved: 0, AppRejected: 0}
	cs, err := o.q.CountApplications(ctx)
	if err != nil {
		return nil, false, nil, err
	}
	for _, c := range cs {
		counts[c.Status] = c.N
	}
	return out, more, counts, nil
}

func reviewReason(s string) (string, error) {
	s = strings.TrimSpace(s)
	if !textLen(s, 5, 500) {
		return "", fmt.Errorf("%w: write a reason of 5 to 500 characters; the partner sees it", ErrInvalid)
	}
	return s, nil
}

// Decide asks for changes or rejects, with a reason the partner sees.
func (o *Onboarding) Decide(ctx context.Context, id, reviewer uuid.UUID, status, reason string) (*Application, error) {
	if status != AppChangesRequested && status != AppRejected {
		return nil, fmt.Errorf("%w: unknown decision", ErrInvalid)
	}
	reason, err := reviewReason(reason)
	if err != nil {
		return nil, err
	}
	n, err := o.q.DecideApplication(ctx, catalogdb.DecideApplicationParams{
		ID: id, Status: status, Reason: reason, ReviewedBy: pgtype.UUID{Bytes: reviewer, Valid: true},
	})
	if err != nil {
		return nil, err
	}
	if n == 0 {
		return nil, o.notWaiting(ctx, id)
	}
	return o.Get(ctx, id)
}

func (o *Onboarding) notWaiting(ctx context.Context, id uuid.UUID) error {
	if _, err := o.Get(ctx, id); err != nil {
		return err
	}
	return fmt.Errorf("%w: this application isn't waiting for review", ErrConflict)
}

// Approve creates the restaurant and makes the applicant its owner. If the
// owner's access couldn't be set, the restaurant still exists and approving
// again retries only that step.
func (o *Onboarding) Approve(ctx context.Context, id, reviewer uuid.UUID) (*Application, error) {
	a, err := o.Get(ctx, id)
	if err != nil {
		return nil, err
	}
	switch {
	case a.Status == AppApproved && a.OwnerAccess:
		return a, nil
	case a.Status == AppApproved:
		// retry the grant below
	case a.Status != AppSubmitted:
		return nil, o.notWaiting(ctx, id)
	default:
		err = pgx.BeginFunc(ctx, o.pool, func(tx pgx.Tx) error {
			q := o.q.WithTx(tx)
			slug, err := uniqueSlug(ctx, q, a.OutletName+" "+a.Area)
			if err != nil {
				return err
			}
			rid, err := q.CreateRestaurantFromApplication(ctx, catalogdb.CreateRestaurantFromApplicationParams{Slug: slug, ApplicationID: id})
			if err != nil {
				return err
			}
			n, err := q.ApproveApplication(ctx, catalogdb.ApproveApplicationParams{
				ID: id, RestaurantID: pgtype.UUID{Bytes: rid, Valid: true}, ReviewedBy: pgtype.UUID{Bytes: reviewer, Valid: true},
			})
			if err == nil && n == 0 {
				err = fmt.Errorf("%w: this application isn't waiting for review", ErrConflict)
			}
			a.RestaurantID = &rid
			return err
		})
		if err != nil {
			return nil, err
		}
	}
	if err := o.identity.GrantOwner(ctx, a.userID, *a.RestaurantID); err != nil {
		o.log.Error("onboarding: grant owner", "application", id, "err", err)
		return nil, ErrGrantPending
	}
	if err := o.q.MarkRoleGranted(ctx, id); err != nil {
		return nil, err
	}
	return o.Get(ctx, id)
}

var slugJunk = regexp.MustCompile(`[^a-z0-9]+`)

func slugify(s string) string {
	s = strings.Trim(slugJunk.ReplaceAllString(strings.ToLower(s), "-"), "-")
	if len(s) > 60 {
		s = strings.TrimRight(s[:60], "-")
	}
	if s == "" {
		s = "restaurant"
	}
	return s
}

func uniqueSlug(ctx context.Context, q *catalogdb.Queries, name string) (string, error) {
	base := slugify(name)
	for i := 1; i <= 50; i++ {
		s := base
		if i > 1 {
			s = fmt.Sprintf("%s-%d", base, i)
		}
		taken, err := q.SlugTaken(ctx, s)
		if err != nil {
			return "", err
		}
		if !taken {
			return s, nil
		}
	}
	return base + "-" + uuid.NewString()[:8], nil
}
