package dispatch

// Rider operations (#24): KYC, zone, cash in hand and deposits, incentives,
// the weekly statement, SOS and the customer-not-reachable flow.

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/kaushik199501/food-delivery-app/backend/internal/dispatch/dispatchdb"
	"github.com/kaushik199501/food-delivery-app/backend/internal/platform/geo"
	"github.com/kaushik199501/food-delivery-app/backend/internal/platform/kyc"
	"github.com/kaushik199501/food-delivery-app/backend/internal/platform/settings"
)

// TopicRiderMoney carries money events the ledger books: cash deposits and
// incentive bonuses. Written through dispatch.outbox, so none are lost.
const TopicRiderMoney = "dispatch.rider_money"

// Money event kinds.
const (
	MoneyCashDeposit = "cash_deposit"
	MoneyIncentive   = "incentive"
)

// MoneyEvent is one rider money movement. Ref is unique per event (the
// deposit or award id), so the ledger books each one once.
type MoneyEvent struct {
	Kind        string    `json:"kind"`
	Ref         uuid.UUID `json:"ref"`
	RiderID     uuid.UUID `json:"rider_id"`
	AmountPaise int64     `json:"amount_paise"`
	Memo        string    `json:"memo"`
	At          time.Time `json:"at"`
}

var (
	errKYCNeeded   = newErr(http.StatusForbidden, "kyc_needed", "finish your documents before going online")
	errKYCDone     = newErr(http.StatusConflict, "kyc_done", "your documents are already verified; contact support to change them")
	errNoKYCStore  = newErr(http.StatusServiceUnavailable, "kyc_unavailable", "document checks are not available right now")
	errTripOver    = newErr(http.StatusConflict, "trip_over", "this delivery has already ended")
	errNotYours    = newErr(http.StatusNotFound, "not_found", "this isn't your delivery")
	errNotPicked   = newErr(http.StatusConflict, "not_picked_up", "collect the food from the restaurant first")
	errTooFar      = newErr(http.StatusConflict, "too_far", "go to the customer's address first")
	errWaitMore    = newErr(http.StatusConflict, "wait_more", "please wait the full time and call the customer first")
	errBadPhoto    = newErr(http.StatusBadRequest, "invalid_photo", "send a JPEG or PNG photo up to 5 MB")
	errDepositHigh = newErr(http.StatusBadRequest, "deposit_too_high", "that's more than the cash the rider holds")
)

// ---------- Rules ----------

// RiderRules are the admin-editable rider settings (key "rider_rules").
type RiderRules struct {
	// Above this much cash held, a rider gets no cash-on-delivery orders
	// until they deposit.
	CashLimitPaise int64 `json:"cash_limit_paise"`
	// Customer not reachable: wait this long at the door and call at least
	// this many times before the order can be closed.
	UnreachableWaitMinutes int `json:"unreachable_wait_minutes"`
	UnreachableMinCalls    int `json:"unreachable_min_calls"`
	// Food goes back to the restaurant if it is this close to the door;
	// further away the rider discards it.
	ReturnWithinM int `json:"return_within_m"`
	// The rider must be this close to the address to start the wait.
	AtDoorM int `json:"at_door_m"`
	// Shifts (#50): the part of the hours a rider must be online to have
	// attended, and how long before the start they can still cancel.
	ShiftAttendPct     int `json:"shift_attend_pct"`
	ShiftCancelMinutes int `json:"shift_cancel_minutes"`
	// Fraud checks (#53): refuse positions from fake GPS apps, the fastest a
	// rider can move between two positions, and how many false-looking ones
	// put a rider in the queue.
	RefuseFakeGPS bool `json:"refuse_fake_gps"`
	MaxSpeedKmh   int  `json:"max_speed_kmh"`
	RiskSigns     int  `json:"risk_signs"`
	// Insurance shown on the rider's help page.
	InsurerName        string `json:"insurer_name"`
	InsuranceHelpline  string `json:"insurance_helpline"`
	AccidentCoverPaise int64  `json:"accident_cover_paise"`
	HospitalCoverPaise int64  `json:"hospital_cover_paise"`
}

// DefaultRiderRules are the launch defaults.
func DefaultRiderRules() RiderRules {
	return RiderRules{
		CashLimitPaise: 200000, UnreachableWaitMinutes: 8, UnreachableMinCalls: 2, ReturnWithinM: 2000, AtDoorM: 300,
		ShiftAttendPct: 80, ShiftCancelMinutes: 60,
		RefuseFakeGPS: true, MaxSpeedKmh: 150, RiskSigns: 3,
		InsurerName: "", InsuranceHelpline: "", AccidentCoverPaise: 100000000, HospitalCoverPaise: 10000000,
	}
}

// Validate keeps admin edits sane.
func (r RiderRules) Validate() error {
	switch {
	case r.CashLimitPaise < 50000 || r.CashLimitPaise > 2000000:
		return errors.New("cash limit must be between ₹500 and ₹20,000")
	case r.UnreachableWaitMinutes < 3 || r.UnreachableWaitMinutes > 30:
		return errors.New("waiting time must be 3 to 30 minutes")
	case r.UnreachableMinCalls < 1 || r.UnreachableMinCalls > 5:
		return errors.New("calls needed must be 1 to 5")
	case r.ReturnWithinM < 0 || r.ReturnWithinM > 10000:
		return errors.New("return distance must be 0 to 10 km")
	case r.AtDoorM < 50 || r.AtDoorM > 1000:
		return errors.New("distance from the door must be 50 to 1000 m")
	case r.ShiftAttendPct < 10 || r.ShiftAttendPct > 100:
		return errors.New("time online for a shift must be 10 to 100%")
	case r.ShiftCancelMinutes < 0 || r.ShiftCancelMinutes > 1440:
		return errors.New("shifts can be cancelled until 0 to 1440 minutes before")
	case r.MaxSpeedKmh < 80 || r.MaxSpeedKmh > 500:
		return errors.New("the top speed must be 80 to 500 km/h")
	case r.RiskSigns < 1 || r.RiskSigns > 100:
		return errors.New("false positions before a check must be 1 to 100")
	case r.AccidentCoverPaise < 0 || r.HospitalCoverPaise < 0:
		return errors.New("cover amounts must not be negative")
	case len(r.InsurerName) > 80 || len(r.InsuranceHelpline) > 30:
		return errors.New("insurer name or helpline is too long")
	}
	return nil
}

// RiderRules in force now.
func (s *Service) RiderRules(ctx context.Context) RiderRules { return s.riders.Get(ctx) }

// SetRiderRules saves an admin's change.
func (s *Service) SetRiderRules(ctx context.Context, v RiderRules, by uuid.UUID) error {
	err := s.riders.Put(ctx, v, by)
	if errors.Is(err, settings.ErrInvalid) {
		return &Error{Status: http.StatusBadRequest, Code: "invalid_request", Message: strings.TrimPrefix(err.Error(), settings.ErrInvalid.Error()+": ")}
	}
	return err
}

func day(t time.Time) pgtype.Date { return pgtype.Date{Time: t, Valid: true} }

// today is the current date in India.
func (s *Service) today() (pgtype.Date, time.Time) {
	n := s.now().In(ist)
	midnight := time.Date(n.Year(), n.Month(), n.Day(), 0, 0, 0, 0, ist)
	return pgtype.Date{Time: time.Date(n.Year(), n.Month(), n.Day(), 0, 0, 0, 0, time.UTC), Valid: true}, midnight
}

// ---------- KYC and profile ----------

// Vehicles a rider can deliver on.
var Vehicles = []string{"bicycle", "scooter", "motorbike", "ev_scooter"}

// KYCInput is what the rider types on the documents screen.
type KYCInput struct {
	FullName      string `json:"full_name"`
	Vehicle       string `json:"vehicle"`
	VehicleNumber string `json:"vehicle_number"`
	LicenceNumber string `json:"licence_number"`
	PAN           string `json:"pan"`
	BankAccount   string `json:"bank_account"`
	IFSC          string `json:"ifsc"`
}

// sealedKYC is the encrypted part (never returned by any endpoint).
type sealedKYC struct {
	LicenceNumber string `json:"licence_number,omitempty"`
	PAN           string `json:"pan"`
	BankAccount   string `json:"bank_account"`
	IFSC          string `json:"ifsc"`
}

// RiderProfile is what the rider (and an admin) sees of the documents.
type RiderProfile struct {
	RiderID       uuid.UUID            `json:"rider_id"`
	FullName      string               `json:"full_name"`
	Vehicle       string               `json:"vehicle"`
	VehicleNumber string               `json:"vehicle_number"`
	KYCStatus     string               `json:"kyc_status"`
	Masked        map[string]string    `json:"masked"`
	Checks        map[string]kyc.Check `json:"checks"`
	KYCAt         *time.Time           `json:"kyc_at,omitempty"`
	ZoneID        *uuid.UUID           `json:"zone_id,omitempty"`
	CashPaise     int64                `json:"cash_paise"`
	CreatedAt     *time.Time           `json:"created_at,omitempty"`
}

func profileOf(id uuid.UUID, name, vehicle, plate, status string, masked, checks []byte, at *time.Time, zone uuid.NullUUID, cash int64) RiderProfile {
	p := RiderProfile{RiderID: id, FullName: name, Vehicle: vehicle, VehicleNumber: plate, KYCStatus: status, KYCAt: at, CashPaise: cash,
		Masked: map[string]string{}, Checks: map[string]kyc.Check{}}
	_ = json.Unmarshal(masked, &p.Masked)
	_ = json.Unmarshal(checks, &p.Checks)
	if zone.Valid {
		p.ZoneID = &zone.UUID
	}
	return p
}

// Profile returns the rider's documents state.
func (s *Service) Profile(ctx context.Context, riderID uuid.UUID) (*RiderProfile, error) {
	r, err := s.q.GetRider(ctx, riderID)
	if errors.Is(err, pgx.ErrNoRows) {
		return &RiderProfile{RiderID: riderID, KYCStatus: "none", Masked: map[string]string{}, Checks: map[string]kyc.Check{}}, nil
	}
	if err != nil {
		return nil, err
	}
	p := profileOf(r.RiderID, r.FullName, r.Vehicle, r.VehicleNumber, r.KycStatus, r.KycMasked, r.KycChecks, r.KycAt, r.ZoneID, r.CashPaise)
	return &p, nil
}

// checkKYC normalises the input and lists problems per field.
func checkKYC(in *KYCInput) map[string]string {
	in.FullName = strings.Join(strings.Fields(in.FullName), " ")
	in.VehicleNumber = kyc.Compact(in.VehicleNumber)
	in.LicenceNumber = kyc.Compact(in.LicenceNumber)
	in.PAN = kyc.Compact(in.PAN)
	in.BankAccount = kyc.Compact(in.BankAccount)
	in.IFSC = kyc.Compact(in.IFSC)
	bad := map[string]string{}
	if n := len([]rune(in.FullName)); n < 2 || n > 80 {
		bad["full_name"] = "Type your name as on your licence or PAN"
	}
	if !slices.Contains(Vehicles, in.Vehicle) {
		bad["vehicle"] = "Choose your vehicle"
	}
	motor := in.Vehicle != "bicycle"
	if motor && !kyc.ValidPlate(in.VehicleNumber) {
		bad["vehicle_number"] = "Type the number plate, like WB02AB1234"
	}
	if motor && !kyc.ValidLicence(in.LicenceNumber) {
		bad["licence_number"] = "Type the 15-character licence number, like WB0620190012345"
	}
	if !motor {
		in.VehicleNumber, in.LicenceNumber = "", ""
	}
	if !kyc.ValidPAN(in.PAN) {
		bad["pan"] = "Type the 10-character PAN, like ABCPD1234E"
	}
	if !kyc.ValidAccount(in.BankAccount) {
		bad["bank_account"] = "Type the account number (9 to 18 digits)"
	}
	if !kyc.ValidIFSC(in.IFSC) {
		bad["ifsc"] = "Type the 11-character IFSC, like SBIN0001234"
	}
	return bad
}

// SubmitKYC checks the rider's documents (simulated until a provider is
// chosen) and saves them encrypted. All checks pass: verified at once.
func (s *Service) SubmitKYC(ctx context.Context, riderID uuid.UUID, in KYCInput) (*RiderProfile, error) {
	if s.kyc == nil {
		return nil, errNoKYCStore
	}
	if cur, err := s.q.GetRider(ctx, riderID); err == nil && cur.KycStatus == "verified" {
		return nil, errKYCDone
	} else if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return nil, err
	}
	if bad := checkKYC(&in); len(bad) > 0 {
		return nil, &Error{Status: http.StatusBadRequest, Code: "invalid_request", Message: "please check the highlighted fields", Fields: bad}
	}
	now := s.now()
	checks := map[string]kyc.Check{
		"pan":  kyc.Simulate(now, in.PAN, "PAN valid, name on record: "+strings.ToUpper(in.FullName), "PAN not found"),
		"bank": kyc.Simulate(now, in.BankAccount, "₹1 credited, account holder: "+strings.ToUpper(in.FullName), "Bank couldn't credit this account"),
	}
	masked := map[string]string{"pan": kyc.Last4(in.PAN), "bank_account": kyc.Last4(in.BankAccount), "ifsc": in.IFSC}
	if in.LicenceNumber != "" {
		checks["licence"] = kyc.Simulate(now, in.LicenceNumber, "Licence valid for two-wheelers", "No valid licence with this number")
		masked["licence_number"] = kyc.Last4(in.LicenceNumber)
	}
	status := "verified"
	for _, c := range checks {
		if !c.Verified() {
			status = "failed"
		}
	}
	plain, _ := json.Marshal(sealedKYC{LicenceNumber: in.LicenceNumber, PAN: in.PAN, BankAccount: in.BankAccount, IFSC: in.IFSC})
	sealed, err := s.kyc.Seal(plain, []byte("rider:"+riderID.String()))
	if err != nil {
		return nil, err
	}
	mb, _ := json.Marshal(masked)
	cb, _ := json.Marshal(checks)
	r, err := s.q.SaveRiderKYC(ctx, dispatchdb.SaveRiderKYCParams{
		RiderID: riderID, FullName: in.FullName, Vehicle: in.Vehicle, VehicleNumber: in.VehicleNumber,
		KycStatus: status, KycSealed: sealed, KycMasked: mb, KycChecks: cb,
	})
	if err != nil {
		return nil, err
	}
	p := profileOf(r.RiderID, r.FullName, r.Vehicle, r.VehicleNumber, r.KycStatus, r.KycMasked, r.KycChecks, r.KycAt, r.ZoneID, r.CashPaise)
	return &p, nil
}

// SetZone records the zone the rider works in (a catalog zone id; nil clears it).
func (s *Service) SetZone(ctx context.Context, riderID uuid.UUID, zone *uuid.UUID) (*RiderProfile, error) {
	z := uuid.NullUUID{}
	if zone != nil {
		z = uuid.NullUUID{UUID: *zone, Valid: true}
	}
	r, err := s.q.SetRiderZone(ctx, dispatchdb.SetRiderZoneParams{RiderID: riderID, ZoneID: z})
	if err != nil {
		return nil, err
	}
	p := profileOf(r.RiderID, r.FullName, r.Vehicle, r.VehicleNumber, r.KycStatus, r.KycMasked, r.KycChecks, r.KycAt, r.ZoneID, r.CashPaise)
	return &p, nil
}

// readyToWork refuses riders whose documents aren't verified.
func (s *Service) readyToWork(ctx context.Context, riderID uuid.UUID) error {
	r, err := s.q.GetRider(ctx, riderID)
	if errors.Is(err, pgx.ErrNoRows) {
		return errKYCNeeded
	}
	if err != nil {
		return err
	}
	if r.KycStatus != "verified" {
		return errKYCNeeded
	}
	return nil
}

// RiderBank is where a rider's pay goes.
type RiderBank struct {
	RiderID    uuid.UUID `json:"rider_id"`
	BankHolder string    `json:"bank_holder_name"`
	BankLast4  string    `json:"bank_account_last4"`
	BankIFSC   string    `json:"bank_ifsc"`
}

// RiderBanks answers for verified riders; others are left out.
func (s *Service) RiderBanks(ctx context.Context, ids []uuid.UUID) ([]RiderBank, error) {
	rows, err := s.q.RiderBanks(ctx, ids)
	if err != nil {
		return nil, err
	}
	out := make([]RiderBank, len(rows))
	for i, r := range rows {
		var m map[string]string
		_ = json.Unmarshal(r.KycMasked, &m)
		digits := m["bank_account"]
		if len(digits) > 4 {
			digits = digits[len(digits)-4:]
		}
		out[i] = RiderBank{RiderID: r.RiderID, BankHolder: r.FullName, BankLast4: digits, BankIFSC: m["ifsc"]}
	}
	return out, nil
}

// ---------- After a delivery: cash and incentives ----------

// afterDelivery runs in finish's transaction: adds cash collected to what
// the rider holds and awards any daily bonus the trip completed.
func (s *Service) afterDelivery(ctx context.Context, q *dispatchdb.Queries, job dispatchdb.DispatchJob) error {
	rid := job.RiderID.UUID
	if job.CashPaise > 0 {
		if err := q.AddRiderCash(ctx, dispatchdb.AddRiderCashParams{RiderID: rid, DeltaPaise: job.CashPaise}); err != nil {
			return err
		}
	}
	today, midnight := s.today()
	zone, level := uuid.NullUUID{}, LevelBronze
	if r, err := q.GetRider(ctx, rid); err == nil {
		zone, level = r.ZoneID, r.Level
	} else if !errors.Is(err, pgx.ErrNoRows) {
		return err
	}
	running, err := q.RunningIncentives(ctx, dispatchdb.RunningIncentivesParams{Day: today, ZoneID: zone})
	if err != nil || len(running) == 0 {
		return err
	}
	done, err := q.CountDeliveredSince(ctx, dispatchdb.CountDeliveredSinceParams{RiderID: job.RiderID, Since: &midnight})
	if err != nil {
		return err
	}
	for _, inc := range running {
		if done < inc.TripsTarget {
			continue
		}
		a, err := q.AwardIncentive(ctx, dispatchdb.AwardIncentiveParams{IncentiveID: inc.ID, RiderID: rid, Day: today,
			BonusPaise: withBonus(inc.BonusPaise, s.LevelRules(ctx).Goal(level).BonusPct)})
		if errors.Is(err, pgx.ErrNoRows) {
			continue // already given today
		}
		if err != nil {
			return err
		}
		if err := s.moneyOut(ctx, q, MoneyEvent{Kind: MoneyIncentive, Ref: a.ID, RiderID: rid, AmountPaise: a.BonusPaise, Memo: "Bonus: " + inc.Title, At: s.now()}); err != nil {
			return err
		}
	}
	return nil
}

func (s *Service) moneyOut(ctx context.Context, q *dispatchdb.Queries, e MoneyEvent) error {
	b, err := json.Marshal(e)
	if err != nil {
		return err
	}
	return q.InsertOutbox(ctx, dispatchdb.InsertOutboxParams{Topic: TopicRiderMoney, Key: e.RiderID.String(), Payload: b})
}

// ---------- Cash ----------

// Deposit is cash a rider handed in.
type Deposit struct {
	ID          uuid.UUID `json:"id"`
	AmountPaise int64     `json:"amount_paise"`
	Method      string    `json:"method"`
	Reference   string    `json:"reference"`
	CreatedAt   time.Time `json:"created_at"`
}

// Cash is the rider's cash screen.
type Cash struct {
	CashPaise      int64     `json:"cash_paise"`
	CashLimitPaise int64     `json:"cash_limit_paise"`
	OverLimit      bool      `json:"over_limit"`
	Deposits       []Deposit `json:"deposits"`
}

// RiderCash returns the cash held, the limit and recent deposits.
func (s *Service) RiderCash(ctx context.Context, riderID uuid.UUID) (*Cash, error) {
	out := &Cash{CashLimitPaise: s.RiderRules(ctx).CashLimitPaise, Deposits: []Deposit{}}
	if r, err := s.q.GetRider(ctx, riderID); err == nil {
		out.CashPaise = r.CashPaise
	} else if !errors.Is(err, pgx.ErrNoRows) {
		return nil, err
	}
	out.OverLimit = out.CashPaise >= out.CashLimitPaise
	rows, err := s.q.ListDeposits(ctx, dispatchdb.ListDepositsParams{RiderID: riderID, MaxRows: 20})
	if err != nil {
		return nil, err
	}
	for _, d := range rows {
		out.Deposits = append(out.Deposits, Deposit{ID: d.ID, AmountPaise: d.AmountPaise, Method: d.Method, Reference: d.Reference, CreatedAt: d.CreatedAt})
	}
	return out, nil
}

// RecordDeposit books cash a rider handed in at a hub or paid by UPI to the
// company account (an admin records it after checking).
func (s *Service) RecordDeposit(ctx context.Context, riderID uuid.UUID, amount int64, method, reference string, by uuid.UUID) (*Deposit, error) {
	reference = strings.TrimSpace(reference)
	if amount <= 0 || (method != "hub" && method != "upi") || len(reference) > 80 {
		return nil, newErr(http.StatusBadRequest, "invalid_request", "give an amount, the method (hub or upi) and a reference up to 80 characters")
	}
	var d dispatchdb.DispatchCashDeposit
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		q := s.q.WithTx(tx)
		r, err := q.GetRider(ctx, riderID)
		if errors.Is(err, pgx.ErrNoRows) || (err == nil && amount > r.CashPaise) {
			return errDepositHigh
		}
		if err != nil {
			return err
		}
		if d, err = q.InsertDeposit(ctx, dispatchdb.InsertDepositParams{
			RiderID: riderID, AmountPaise: amount, Method: method, Reference: reference, RecordedBy: nullID(by),
		}); err != nil {
			return err
		}
		if err := q.AddRiderCash(ctx, dispatchdb.AddRiderCashParams{RiderID: riderID, DeltaPaise: -amount}); err != nil {
			return err
		}
		memo := "Cash deposit (" + method + ")"
		if reference != "" {
			memo += " " + reference
		}
		return s.moneyOut(ctx, q, MoneyEvent{Kind: MoneyCashDeposit, Ref: d.ID, RiderID: riderID, AmountPaise: amount, Memo: memo, At: s.now()})
	})
	if err != nil {
		return nil, err
	}
	return &Deposit{ID: d.ID, AmountPaise: d.AmountPaise, Method: d.Method, Reference: d.Reference, CreatedAt: d.CreatedAt}, nil
}

// ---------- Incentives ----------

// Incentive is a daily trip target with a bonus.
type Incentive struct {
	ID          uuid.UUID  `json:"id"`
	Title       string     `json:"title"`
	ZoneID      *uuid.UUID `json:"zone_id,omitempty"`
	TripsTarget int32      `json:"trips_target"`
	BonusPaise  int64      `json:"bonus_paise"`
	StartsOn    string     `json:"starts_on"`
	EndsOn      string     `json:"ends_on"`
	Active      bool       `json:"active"`
	// Rider view only: trips done today and whether the bonus is earned.
	TripsDone *int32 `json:"trips_done,omitempty"`
	Earned    *bool  `json:"earned,omitempty"`
	// The part of BonusPaise the rider's level adds (#51).
	LevelExtraPaise int64 `json:"level_extra_paise,omitempty"`
}

func incentiveOf(i dispatchdb.DispatchIncentive) Incentive {
	out := Incentive{ID: i.ID, Title: i.Title, TripsTarget: i.TripsTarget, BonusPaise: i.BonusPaise,
		StartsOn: i.StartsOn.Time.Format(time.DateOnly), EndsOn: i.EndsOn.Time.Format(time.DateOnly), Active: i.Active}
	if i.ZoneID.Valid {
		out.ZoneID = &i.ZoneID.UUID
	}
	return out
}

// IncentiveInput is an admin's create or edit.
type IncentiveInput struct {
	Title       string     `json:"title"`
	ZoneID      *uuid.UUID `json:"zone_id"`
	TripsTarget int32      `json:"trips_target"`
	BonusPaise  int64      `json:"bonus_paise"`
	StartsOn    string     `json:"starts_on"`
	EndsOn      string     `json:"ends_on"`
	Active      bool       `json:"active"`
}

func (in *IncentiveInput) check() (pgtype.Date, pgtype.Date, error) {
	in.Title = strings.TrimSpace(in.Title)
	bad := func(m string) (pgtype.Date, pgtype.Date, error) {
		return pgtype.Date{}, pgtype.Date{}, newErr(http.StatusBadRequest, "invalid_request", m)
	}
	if in.Title == "" || len([]rune(in.Title)) > 80 {
		return bad("give the incentive a title (up to 80 characters)")
	}
	if in.TripsTarget < 1 || in.TripsTarget > 100 {
		return bad("trips needed must be 1 to 100")
	}
	if in.BonusPaise < 100 || in.BonusPaise > 500000 {
		return bad("bonus must be ₹1 to ₹5,000")
	}
	a, err1 := time.Parse(time.DateOnly, in.StartsOn)
	b, err2 := time.Parse(time.DateOnly, in.EndsOn)
	if err1 != nil || err2 != nil || b.Before(a) {
		return bad("give a start and end date (YYYY-MM-DD), end on or after start")
	}
	return day(a), day(b), nil
}

func nullZone(z *uuid.UUID) uuid.NullUUID {
	if z == nil {
		return uuid.NullUUID{}
	}
	return uuid.NullUUID{UUID: *z, Valid: true}
}

// Incentives lists every incentive for the admin.
func (s *Service) Incentives(ctx context.Context) ([]Incentive, error) {
	rows, err := s.q.ListIncentives(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]Incentive, len(rows))
	for i, r := range rows {
		out[i] = incentiveOf(r)
	}
	return out, nil
}

// SaveIncentive creates (id nil) or updates an incentive.
func (s *Service) SaveIncentive(ctx context.Context, id *uuid.UUID, in IncentiveInput, by uuid.UUID) (*Incentive, error) {
	from, to, err := in.check()
	if err != nil {
		return nil, err
	}
	var row dispatchdb.DispatchIncentive
	if id == nil {
		row, err = s.q.CreateIncentive(ctx, dispatchdb.CreateIncentiveParams{
			Title: in.Title, ZoneID: nullZone(in.ZoneID), TripsTarget: in.TripsTarget, BonusPaise: in.BonusPaise,
			StartsOn: from, EndsOn: to, Active: in.Active, CreatedBy: nullID(by),
		})
	} else {
		row, err = s.q.UpdateIncentive(ctx, dispatchdb.UpdateIncentiveParams{
			ID: *id, Title: in.Title, ZoneID: nullZone(in.ZoneID), TripsTarget: in.TripsTarget, BonusPaise: in.BonusPaise,
			StartsOn: from, EndsOn: to, Active: in.Active,
		})
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, newErr(http.StatusNotFound, "not_found", "no such incentive")
		}
	}
	if err != nil {
		return nil, err
	}
	out := incentiveOf(row)
	return &out, nil
}

// TodayIncentives is the rider's list for today with progress.
func (s *Service) TodayIncentives(ctx context.Context, riderID uuid.UUID) ([]Incentive, error) {
	today, midnight := s.today()
	zone, level := uuid.NullUUID{}, LevelBronze
	if r, err := s.q.GetRider(ctx, riderID); err == nil {
		zone, level = r.ZoneID, r.Level
	} else if !errors.Is(err, pgx.ErrNoRows) {
		return nil, err
	}
	running, err := s.q.RunningIncentives(ctx, dispatchdb.RunningIncentivesParams{Day: today, ZoneID: zone})
	if err != nil {
		return nil, err
	}
	done, err := s.q.CountDeliveredSince(ctx, dispatchdb.CountDeliveredSinceParams{RiderID: nullID(riderID), Since: &midnight})
	if err != nil {
		return nil, err
	}
	awards, err := s.q.AwardsOn(ctx, dispatchdb.AwardsOnParams{RiderID: riderID, Day: today})
	if err != nil {
		return nil, err
	}
	got := map[uuid.UUID]int64{}
	for _, a := range awards {
		got[a.IncentiveID] = a.BonusPaise
	}
	pct := s.LevelRules(ctx).Goal(level).BonusPct
	out := make([]Incentive, len(running))
	for i, r := range running {
		out[i] = incentiveOf(r)
		paid, e := got[r.ID]
		d := min(done, r.TripsTarget)
		if !e {
			paid = withBonus(r.BonusPaise, pct)
		}
		out[i].BonusPaise, out[i].LevelExtraPaise = paid, max(0, paid-r.BonusPaise)
		out[i].TripsDone, out[i].Earned = &d, &e
	}
	return out, nil
}

// ---------- Weekly statement ----------

// Week is one week (Monday to Sunday, India time) of a rider's money.
type Week struct {
	Week         string `json:"week"` // the Monday, YYYY-MM-DD
	Trips        int32  `json:"trips"`
	TripPayPaise int64  `json:"trip_pay_paise"`
	TipsPaise    int64  `json:"tips_paise"`
	BonusPaise   int64  `json:"bonus_paise"`
	EarnedPaise  int64  `json:"earned_paise"` // trip pay + tips + bonus
	CashPaise    int64  `json:"cash_paise"`   // collected at doors
	DepositPaise int64  `json:"deposit_paise"`
	// NetPaise > 0: the company owes the rider; < 0: the rider owes cash.
	NetPaise int64 `json:"net_paise"`
}

// Weeks returns the last n weeks, newest first, including empty ones.
func (s *Service) Weeks(ctx context.Context, riderID uuid.UUID, n int) ([]Week, error) {
	_, midnight := s.today()
	monday := midnight.AddDate(0, 0, -((int(midnight.Weekday()) + 6) % 7))
	since := monday.AddDate(0, 0, -7*(n-1))
	trips, err := s.q.WeeklyTrips(ctx, dispatchdb.WeeklyTripsParams{RiderID: nullID(riderID), Since: &since})
	if err != nil {
		return nil, err
	}
	bonuses, err := s.q.WeeklyBonuses(ctx, dispatchdb.WeeklyBonusesParams{RiderID: riderID, Since: since})
	if err != nil {
		return nil, err
	}
	deposits, err := s.q.WeeklyDeposits(ctx, dispatchdb.WeeklyDepositsParams{RiderID: riderID, Since: since})
	if err != nil {
		return nil, err
	}
	key := func(d pgtype.Date) string { return d.Time.Format(time.DateOnly) }
	weeks := make([]Week, n)
	at := map[string]*Week{}
	for i := range weeks {
		w := monday.AddDate(0, 0, -7*i).Format(time.DateOnly)
		weeks[i].Week = w
		at[w] = &weeks[i]
	}
	for _, t := range trips {
		if w := at[key(t.Week)]; w != nil {
			w.Trips, w.TripPayPaise, w.TipsPaise, w.CashPaise = t.Trips, t.PayoutPaise, t.TipPaise, t.CashPaise
		}
	}
	for _, b := range bonuses {
		if w := at[key(b.Week)]; w != nil {
			w.BonusPaise = b.BonusPaise
		}
	}
	for _, d := range deposits {
		if w := at[key(d.Week)]; w != nil {
			w.DepositPaise = d.DepositPaise
		}
	}
	for i := range weeks {
		w := &weeks[i]
		w.EarnedPaise = w.TripPayPaise + w.TipsPaise + w.BonusPaise
		w.NetPaise = w.EarnedPaise - w.CashPaise + w.DepositPaise
	}
	return weeks, nil
}

// ---------- SOS ----------

// SOS is one emergency alert.
type SOS struct {
	ID            uuid.UUID  `json:"id"`
	RiderID       uuid.UUID  `json:"rider_id"`
	RiderName     string     `json:"rider_name,omitempty"`
	VehicleNumber string     `json:"vehicle_number,omitempty"`
	OrderID       *uuid.UUID `json:"order_id,omitempty"`
	Lat           *float64   `json:"lat,omitempty"`
	Lng           *float64   `json:"lng,omitempty"`
	CreatedAt     time.Time  `json:"created_at"`
	ResolvedAt    *time.Time `json:"resolved_at,omitempty"`
	Note          string     `json:"note,omitempty"`
}

func f8(v pgtype.Float8) *float64 {
	if !v.Valid {
		return nil
	}
	return &v.Float64
}

func sosOf(a dispatchdb.DispatchSosAlert) SOS {
	out := SOS{ID: a.ID, RiderID: a.RiderID, Lat: f8(a.Lat), Lng: f8(a.Lng), CreatedAt: a.CreatedAt, ResolvedAt: a.ResolvedAt, Note: a.Note}
	if a.OrderID.Valid {
		out.OrderID = &a.OrderID.UUID
	}
	return out
}

// RaiseSOS records the rider's emergency alert with where they are. Pressing
// again within half an hour returns the same open alert.
func (s *Service) RaiseSOS(ctx context.Context, riderID uuid.UUID, lat, lng *float64) (*SOS, error) {
	if a, err := s.q.RecentOpenSOS(ctx, riderID); err == nil {
		out := sosOf(a)
		return &out, nil
	} else if !errors.Is(err, pgx.ErrNoRows) {
		return nil, err
	}
	p := dispatchdb.InsertSOSParams{RiderID: riderID}
	if lat != nil && lng != nil && geo.Valid(*lat, *lng) {
		p.Lat, p.Lng = pgtype.Float8{Float64: *lat, Valid: true}, pgtype.Float8{Float64: *lng, Valid: true}
	} else if la, ln, ok, err := s.fleet.Position(ctx, riderID); err == nil && ok {
		p.Lat, p.Lng = pgtype.Float8{Float64: la, Valid: true}, pgtype.Float8{Float64: ln, Valid: true}
	}
	if st, err := s.fleet.State(ctx, riderID); err == nil && st.BusyOrderID != nil {
		p.OrderID = nullID(*st.BusyOrderID)
	}
	a, err := s.q.InsertSOS(ctx, p)
	if err != nil {
		return nil, err
	}
	s.log.Warn("dispatch: rider SOS", "rider_id", riderID, "sos_id", a.ID)
	out := sosOf(a)
	return &out, nil
}

// ListSOS returns alerts for the admin, open ones only if asked.
func (s *Service) ListSOS(ctx context.Context, openOnly bool) ([]SOS, error) {
	rows, err := s.q.ListSOS(ctx, openOnly)
	if err != nil {
		return nil, err
	}
	out := make([]SOS, len(rows))
	for i, r := range rows {
		out[i] = sosOf(dispatchdb.DispatchSosAlert{ID: r.ID, RiderID: r.RiderID, OrderID: r.OrderID, Lat: r.Lat, Lng: r.Lng,
			CreatedAt: r.CreatedAt, ResolvedAt: r.ResolvedAt, Note: r.Note})
		out[i].RiderName, out[i].VehicleNumber = r.RiderName, r.VehicleNumber.String
	}
	return out, nil
}

// ResolveSOS closes an alert with what was done.
func (s *Service) ResolveSOS(ctx context.Context, id uuid.UUID, note string, by uuid.UUID) (*SOS, error) {
	note = strings.TrimSpace(note)
	if note == "" || len(note) > 500 {
		return nil, newErr(http.StatusBadRequest, "invalid_request", "say what was done (up to 500 characters)")
	}
	a, err := s.q.ResolveSOS(ctx, dispatchdb.ResolveSOSParams{ID: id, Note: note, ResolvedBy: nullID(by)})
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, newErr(http.StatusNotFound, "not_found", "no open alert with this id")
	}
	if err != nil {
		return nil, err
	}
	out := sosOf(a)
	return &out, nil
}

// ---------- Admin rider list ----------

// AdminRider is one row of the admin's rider list.
type AdminRider struct {
	RiderProfile
	Online bool   `json:"online"`
	Busy   bool   `json:"busy"`
	Level  string `json:"level"`
}

// AdminRiders lists riders newest first, with live online state (one Redis
// round trip for the whole page).
func (s *Service) AdminRiders(ctx context.Context, status, search string) ([]AdminRider, error) {
	p := dispatchdb.AdminListRidersParams{}
	if status != "" {
		p.KycStatus = pgtype.Text{String: status, Valid: true}
	}
	if search = strings.TrimSpace(search); search != "" {
		p.Search = pgtype.Text{String: search, Valid: true}
	}
	rows, err := s.q.AdminListRiders(ctx, p)
	if err != nil {
		return nil, err
	}
	ids := make([]uuid.UUID, len(rows))
	for i, r := range rows {
		ids[i] = r.RiderID
	}
	states, err := s.fleet.States(ctx, ids)
	if err != nil {
		return nil, err
	}
	out := make([]AdminRider, len(rows))
	for i, r := range rows {
		created := r.CreatedAt
		out[i] = AdminRider{RiderProfile: profileOf(r.RiderID, r.FullName, r.Vehicle, r.VehicleNumber, r.KycStatus, r.KycMasked, r.KycChecks, r.KycAt, r.ZoneID, r.CashPaise),
			Online: states[i].Online, Busy: states[i].BusyOrderID != nil, Level: r.Level}
		out[i].CreatedAt = &created
	}
	return out, nil
}

// ---------- Customer not reachable ----------

// Unreachable is the state of a wait at a closed door.
type Unreachable struct {
	OrderID     uuid.UUID  `json:"order_id"`
	StartedAt   time.Time  `json:"started_at"`
	WaitUntil   time.Time  `json:"wait_until"`
	Calls       int32      `json:"calls"`
	CallsNeeded int        `json:"calls_needed"`
	CanClose    bool       `json:"can_close"`
	Outcome     string     `json:"outcome"` // return (to the restaurant) or discard
	ClosedAt    *time.Time `json:"closed_at,omitempty"`
}

func (s *Service) unreachableOf(ctx context.Context, u dispatchdb.DispatchUnreachable, job dispatchdb.DispatchJob) *Unreachable {
	rr := s.RiderRules(ctx)
	out := &Unreachable{OrderID: u.OrderID, StartedAt: u.StartedAt, Calls: u.Calls, CallsNeeded: rr.UnreachableMinCalls, ClosedAt: u.ClosedAt,
		WaitUntil: u.StartedAt.Add(time.Duration(rr.UnreachableWaitMinutes) * time.Minute), Outcome: "discard"}
	if u.Outcome.Valid {
		out.Outcome = u.Outcome.String
	} else if geo.DistanceM(job.PickupLat, job.PickupLng, job.DropLat, job.DropLng) <= rr.ReturnWithinM {
		out.Outcome = "return"
	}
	out.CanClose = u.ClosedAt == nil && !s.now().Before(out.WaitUntil) && int(u.Calls) >= rr.UnreachableMinCalls
	return out
}

// riderJob loads the rider's own picked-up trip.
func (s *Service) riderJob(ctx context.Context, riderID, orderID uuid.UUID) (dispatchdb.DispatchJob, error) {
	job, err := s.q.GetJob(ctx, orderID)
	if errors.Is(err, pgx.ErrNoRows) || (err == nil && (!job.RiderID.Valid || job.RiderID.UUID != riderID)) {
		return job, errNotYours
	}
	if err != nil {
		return job, err
	}
	if job.Status != "assigned" {
		return job, errTripOver
	}
	if job.PickedUpAt == nil {
		return job, errNotPicked
	}
	return job, nil
}

// UnreachableState returns the wait for an order, if one was started.
func (s *Service) UnreachableState(ctx context.Context, riderID, orderID uuid.UUID) (*Unreachable, error) {
	job, err := s.q.GetJob(ctx, orderID)
	if errors.Is(err, pgx.ErrNoRows) || (err == nil && (!job.RiderID.Valid || job.RiderID.UUID != riderID)) {
		return nil, errNotYours
	}
	if err != nil {
		return nil, err
	}
	u, err := s.q.GetUnreachable(ctx, orderID)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, newErr(http.StatusNotFound, "not_found", "no wait started for this order")
	}
	if err != nil {
		return nil, err
	}
	return s.unreachableOf(ctx, u, job), nil
}

// StartUnreachable starts the wait timer. The rider must be at the address.
func (s *Service) StartUnreachable(ctx context.Context, riderID, orderID uuid.UUID) (*Unreachable, error) {
	job, err := s.riderJob(ctx, riderID, orderID)
	if err != nil {
		return nil, err
	}
	lat, lng, ok, err := s.fleet.Position(ctx, riderID)
	if err != nil {
		return nil, err
	}
	if !ok || geo.DistanceM(lat, lng, job.DropLat, job.DropLng) > s.RiderRules(ctx).AtDoorM {
		return nil, errTooFar
	}
	u, err := s.q.StartUnreachable(ctx, dispatchdb.StartUnreachableParams{OrderID: orderID, RiderID: riderID})
	if err != nil {
		return nil, err
	}
	return s.unreachableOf(ctx, u, job), nil
}

// callGap is the least time between two counted call attempts.
const callGap = 20 * time.Second

// CountCall records a call attempt to the customer (calls go through the
// masked-number provider once it is chosen; until then the app dials the
// support line, and the attempt is counted here).
func (s *Service) CountCall(ctx context.Context, riderID, orderID uuid.UUID) (*Unreachable, error) {
	job, err := s.riderJob(ctx, riderID, orderID)
	if err != nil {
		return nil, err
	}
	u, err := s.q.GetUnreachable(ctx, orderID)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, newErr(http.StatusConflict, "not_started", "tap \"Customer not answering\" first")
	}
	if err != nil {
		return nil, err
	}
	if u.LastCallAt == nil || s.now().Sub(*u.LastCallAt) >= callGap {
		if u, err = s.q.CountUnreachableCall(ctx, dispatchdb.CountUnreachableCallParams{OrderID: orderID, RiderID: riderID}); err != nil {
			return nil, err
		}
	}
	return s.unreachableOf(ctx, u, job), nil
}

// CloseUnreachable ends the trip at the door once the wait and calls are
// done, keeping a photo of the door as proof. Orders closes the order with
// the customer at fault; the rider is paid for the trip.
func (s *Service) CloseUnreachable(ctx context.Context, riderID, orderID uuid.UUID, photo []byte) (*Unreachable, error) {
	if s.blobs == nil {
		return nil, errNoKYCStore
	}
	job, err := s.riderJob(ctx, riderID, orderID)
	if err != nil {
		return nil, err
	}
	u, err := s.q.GetUnreachable(ctx, orderID)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, errWaitMore
	}
	if err != nil {
		return nil, err
	}
	st := s.unreachableOf(ctx, u, job)
	if !st.CanClose {
		return nil, errWaitMore
	}
	ct := http.DetectContentType(photo)
	if len(photo) == 0 || len(photo) > 5<<20 || (ct != "image/jpeg" && ct != "image/png") {
		return nil, errBadPhoto
	}
	key := "doorstep/" + orderID.String()
	if err := s.blobs.Put(ctx, key, ct, photo); err != nil {
		return nil, err
	}
	if _, err := s.q.CloseUnreachable(ctx, dispatchdb.CloseUnreachableParams{
		PhotoKey: key, Outcome: pgtype.Text{String: st.Outcome, Valid: true}, OrderID: orderID, RiderID: riderID,
	}); err != nil {
		return nil, err
	}
	if err := s.orders.Undeliverable(ctx, orderID, riderID); err != nil {
		var e *Error
		if errors.As(err, &e) {
			return nil, e
		}
		return nil, err
	}
	// Free the rider now; the order event that follows finds nothing to do.
	if err := s.finish(ctx, orderID, "cancelled"); err != nil {
		return nil, err
	}
	return s.UnreachableState(ctx, riderID, orderID)
}

// DoorstepPhoto returns the photo for an admin or support agent.
func (s *Service) DoorstepPhoto(ctx context.Context, orderID uuid.UUID) ([]byte, error) {
	u, err := s.q.GetUnreachable(ctx, orderID)
	if errors.Is(err, pgx.ErrNoRows) || (err == nil && u.PhotoKey == "") {
		return nil, newErr(http.StatusNotFound, "not_found", "no doorstep photo for this order")
	}
	if err != nil {
		return nil, err
	}
	if s.blobs == nil {
		return nil, errNoKYCStore
	}
	return s.blobs.Get(ctx, u.PhotoKey)
}
