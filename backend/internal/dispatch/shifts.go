package dispatch

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"slices"
	"strconv"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/kaushik199501/food-delivery-app/backend/internal/dispatch/dispatchdb"
)

// Shifts and extra pay (#50).
//
// Ops open shifts (hours, seats, an optional bonus for turning up); riders
// book a seat. Being online during the shift counts as attendance, taken from
// the location pings the app sends anyway. Riders can still work any time
// without a shift.
//
// Extra pay is a fixed amount per trip while it rains or demand is high. It is
// the higher of what ops switched on for the zone (a boost) and the rider's
// share of the surge fee that customer paid. It is part of the pay on the
// offer, so what a rider sees when accepting is what they get.

// TopicShift tells notify about shifts starting soon and shifts called off.
const TopicShift = "dispatch.shift"

// ShiftNews is one message to a rider about a booked shift.
type ShiftNews struct {
	Reason   string    `json:"reason"` // soon, cancelled
	Ref      uuid.UUID `json:"ref"`    // the booking
	RiderID  uuid.UUID `json:"rider_id"`
	StartsAt time.Time `json:"starts_at"`
	EndsAt   time.Time `json:"ends_at"`
	At       time.Time `json:"at"`
}

// shiftDays is how far ahead riders see and book shifts; levels add to it.
const shiftDays = 7

var (
	errNoShift    = newErr(http.StatusNotFound, "not_found", "no such shift")
	errShiftFull  = newErr(http.StatusConflict, "shift_full", "every place on this shift is taken")
	errShiftOver  = newErr(http.StatusConflict, "shift_closed", "this shift can't be booked any more")
	errShiftClash = newErr(http.StatusConflict, "shift_clash", "you already have a shift at that time")
	errShiftLate  = newErr(http.StatusConflict, "shift_too_late", "it's too close to the start to cancel")
	errOtherZone  = newErr(http.StatusForbidden, "other_zone", "this shift is for another zone")
)

// Shift is a shift as a rider sees it.
type Shift struct {
	ID            uuid.UUID  `json:"id"`
	ZoneID        *uuid.UUID `json:"zone_id,omitempty"`
	StartsAt      time.Time  `json:"starts_at"`
	EndsAt        time.Time  `json:"ends_at"`
	BonusPaise    int64      `json:"bonus_paise"` // for turning up; paid, on a past shift
	SeatsLeft     int        `json:"seats_left"`
	Status        string     `json:"status"` // open, booked, attended, missed
	OnlineMinutes int        `json:"online_minutes"`
	Early         bool       `json:"early,omitempty"` // open to this rider's level first (#51)
}

// RiderShifts is the shifts screen.
type RiderShifts struct {
	Shifts []Shift `json:"shifts"` // to come, soonest first
	Past   []Shift `json:"past"`   // the last two weeks, newest first
	// The rules, so the app can explain them.
	CancelMinutes int `json:"cancel_minutes"`
	AttendPct     int `json:"attend_pct"`
}

func zonePtr(z uuid.NullUUID) *uuid.UUID {
	if !z.Valid {
		return nil
	}
	return &z.UUID
}

// ShiftsFor lists what a rider can book and what they booked.
func (s *Service) ShiftsFor(ctx context.Context, riderID uuid.UUID) (*RiderShifts, error) {
	zone, level := uuid.NullUUID{}, LevelBronze
	if r, err := s.q.GetRider(ctx, riderID); err == nil {
		zone, level = r.ZoneID, r.Level
	} else if !errors.Is(err, pgx.ErrNoRows) {
		return nil, err
	}
	now := s.now()
	rows, err := s.q.RiderShifts(ctx, dispatchdb.RiderShiftsParams{RiderID: riderID, Now: now, Until: s.shiftsUntil(ctx, level), ZoneID: zone})
	if err != nil {
		return nil, err
	}
	past, err := s.q.PastShifts(ctx, dispatchdb.PastShiftsParams{RiderID: riderID, Since: now.AddDate(0, 0, -14)})
	if err != nil {
		return nil, err
	}
	rules := s.RiderRules(ctx)
	out := &RiderShifts{Shifts: make([]Shift, len(rows)), Past: make([]Shift, len(past)), CancelMinutes: rules.ShiftCancelMinutes, AttendPct: rules.ShiftAttendPct}
	for i, r := range rows {
		out.Shifts[i] = Shift{ID: r.ID, ZoneID: zonePtr(r.ZoneID), StartsAt: r.StartsAt, EndsAt: r.EndsAt, BonusPaise: r.BonusPaise,
			SeatsLeft: max(0, int(r.Seats-r.Booked)), Status: "open", OnlineMinutes: int(r.OnlineSeconds / 60),
			Early: r.StartsAt.After(now.AddDate(0, 0, shiftDays))}
		if r.Mine {
			out.Shifts[i].Status = "booked"
		}
	}
	for i, r := range past {
		out.Past[i] = Shift{ID: r.ID, ZoneID: zonePtr(r.ZoneID), StartsAt: r.StartsAt, EndsAt: r.EndsAt, BonusPaise: r.BonusPaise,
			Status: r.Status, OnlineMinutes: int(r.OnlineSeconds / 60)}
	}
	return out, nil
}

// shiftsUntil is how far ahead a level can book.
func (s *Service) shiftsUntil(ctx context.Context, level string) time.Time {
	return s.now().AddDate(0, 0, shiftDays+s.LevelRules(ctx).Goal(level).EarlyDays)
}

// BookShift takes a seat. The shift row is locked, so the last seat goes to one rider.
func (s *Service) BookShift(ctx context.Context, riderID, shiftID uuid.UUID) (*RiderShifts, error) {
	if err := s.readyToWork(ctx, riderID); err != nil {
		return nil, err
	}
	r, err := s.q.GetRider(ctx, riderID)
	if err != nil {
		return nil, err
	}
	err = pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		q := s.q.WithTx(tx)
		sh, err := q.GetShiftForUpdate(ctx, shiftID)
		if errors.Is(err, pgx.ErrNoRows) {
			return errNoShift
		}
		if err != nil {
			return err
		}
		switch now := s.now(); {
		case sh.CancelledAt != nil || !sh.StartsAt.After(now) || sh.StartsAt.After(s.shiftsUntil(ctx, r.Level)):
			return errShiftOver
		case sh.ZoneID.Valid && sh.ZoneID != r.ZoneID:
			return errOtherZone
		}
		clash, err := q.ShiftClash(ctx, dispatchdb.ShiftClashParams{RiderID: riderID, ShiftID: shiftID, StartsAt: sh.StartsAt, EndsAt: sh.EndsAt})
		if err != nil {
			return err
		}
		if clash {
			return errShiftClash
		}
		n, err := q.CountShiftBooked(ctx, shiftID)
		if err != nil {
			return err
		}
		if n >= sh.Seats {
			return errShiftFull
		}
		return q.BookShift(ctx, dispatchdb.BookShiftParams{ShiftID: shiftID, RiderID: riderID})
	})
	if err != nil {
		return nil, err
	}
	return s.ShiftsFor(ctx, riderID)
}

// CancelBooking gives the seat back, up to the cut-off before the start.
func (s *Service) CancelBooking(ctx context.Context, riderID, shiftID uuid.UUID) (*RiderShifts, error) {
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		q := s.q.WithTx(tx)
		sh, err := q.GetShiftForUpdate(ctx, shiftID)
		if errors.Is(err, pgx.ErrNoRows) {
			return errNoShift
		}
		if err != nil {
			return err
		}
		if s.now().Add(time.Duration(s.RiderRules(ctx).ShiftCancelMinutes) * time.Minute).After(sh.StartsAt) {
			return errShiftLate
		}
		_, err = q.CancelBooking(ctx, dispatchdb.CancelBookingParams{ShiftID: shiftID, RiderID: riderID})
		return err
	})
	if err != nil {
		return nil, err
	}
	return s.ShiftsFor(ctx, riderID)
}

// RunShifts settles finished shifts and sends reminders, every tick.
func (s *Service) RunShifts(ctx context.Context, tick time.Duration) {
	t := time.NewTicker(tick)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			if err := s.ShiftWork(ctx); err != nil && ctx.Err() == nil {
				s.log.Error("dispatch: shifts failed", "err", err)
			}
		}
	}
}

// ShiftWork is one pass. Two instances can run it at once: each booking
// changes once, and the money and the news go out with the change.
func (s *Service) ShiftWork(ctx context.Context) error {
	now := s.now()
	return pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		q := s.q.WithTx(tx)
		over, err := q.SettleShifts(ctx, dispatchdb.SettleShiftsParams{AttendPct: int32(s.RiderRules(ctx).ShiftAttendPct), Now: now, EndedBefore: now.Add(-time.Minute)})
		if err != nil {
			return err
		}
		for _, b := range over {
			if b.BonusPaise == 0 {
				continue
			}
			memo := "Shift bonus " + b.StartsAt.In(ist).Format("2 Jan 15:04")
			if err := s.moneyOut(ctx, q, MoneyEvent{Kind: MoneyIncentive, Ref: b.ID, RiderID: b.RiderID, AmountPaise: b.BonusPaise, Memo: memo, At: now}); err != nil {
				return err
			}
		}
		soon, err := q.RemindShifts(ctx, dispatchdb.RemindShiftsParams{Now: now, Until: now.Add(30 * time.Minute)})
		if err != nil {
			return err
		}
		for _, b := range soon {
			if err := shiftNews(ctx, q, ShiftNews{Reason: "soon", Ref: b.ID, RiderID: b.RiderID, StartsAt: b.StartsAt, EndsAt: b.EndsAt, At: now}); err != nil {
				return err
			}
		}
		return nil
	})
}

func shiftNews(ctx context.Context, q *dispatchdb.Queries, n ShiftNews) error {
	b, err := json.Marshal(n)
	if err != nil {
		return err
	}
	return q.InsertOutbox(ctx, dispatchdb.InsertOutboxParams{Topic: TopicShift, Key: n.RiderID.String(), Payload: b})
}

// ---------- Extra pay ----------

// Boost is extra pay per trip that is on now.
type Boost struct {
	ID         uuid.UUID  `json:"id"`
	ZoneID     *uuid.UUID `json:"zone_id,omitempty"`
	Reason     string     `json:"reason"` // rain, demand, late_night, festival
	ExtraPaise int64      `json:"extra_paise"`
	EndsAt     time.Time  `json:"ends_at"`
}

func boostOf(b dispatchdb.DispatchBoost) Boost {
	return Boost{ID: b.ID, ZoneID: zonePtr(b.ZoneID), Reason: b.Reason, ExtraPaise: b.ExtraPaise, EndsAt: b.EndsAt}
}

// boostFor is the best boost on now for a zone, or nil. Rows come highest first.
func (s *Service) boostFor(ctx context.Context, zone uuid.NullUUID) (*Boost, error) {
	rows, err := s.q.ActiveBoosts(ctx, s.now())
	if err != nil {
		return nil, err
	}
	for _, r := range rows {
		if !r.ZoneID.Valid || r.ZoneID == zone {
			b := boostOf(r)
			return &b, nil
		}
	}
	return nil, nil
}

// extraFor is what a trip pays on top right now, and why.
func (s *Service) extraFor(ctx context.Context, e OrderEvent) (int64, string, error) {
	extra := (e.SurgeFeePaise*int64(s.Rules(ctx).SurgeSharePct)/100 + 50) / 100 * 100
	reason := e.SurgeReason
	b, err := s.boostFor(ctx, nullZone(e.ZoneID))
	if err != nil {
		return 0, "", err
	}
	if b != nil && b.ExtraPaise >= extra {
		extra, reason = b.ExtraPaise, b.Reason
	}
	if extra == 0 {
		return 0, "", nil
	}
	return extra, reason, nil
}

// ---------- Admin ----------

// ShiftInput opens a shift, on one day or several in a row.
type ShiftInput struct {
	ZoneID     *uuid.UUID `json:"zone_id"`
	Date       string     `json:"date"`  // YYYY-MM-DD, India time
	Start      string     `json:"start"` // HH:MM
	End        string     `json:"end"`   // HH:MM; earlier than start means the next morning
	Days       int        `json:"days"`  // repeat on this many days, 1 to 14
	Seats      int        `json:"seats"`
	BonusPaise int64      `json:"bonus_paise"`
}

// AdminShift is a shift with how it filled up.
type AdminShift struct {
	ID          uuid.UUID  `json:"id"`
	ZoneID      *uuid.UUID `json:"zone_id,omitempty"`
	StartsAt    time.Time  `json:"starts_at"`
	EndsAt      time.Time  `json:"ends_at"`
	Seats       int32      `json:"seats"`
	BonusPaise  int64      `json:"bonus_paise"`
	CancelledAt *time.Time `json:"cancelled_at,omitempty"`
	Booked      int32      `json:"booked"`
	Attended    int32      `json:"attended"`
	Missed      int32      `json:"missed"`
}

func bad(msg string) error { return newErr(http.StatusBadRequest, "invalid_request", msg) }

// CreateShifts opens the shifts and returns how many.
func (s *Service) CreateShifts(ctx context.Context, in ShiftInput, by uuid.UUID) (int, error) {
	from, err1 := time.ParseInLocation("2006-01-02 15:04", in.Date+" "+in.Start, ist)
	to, err2 := time.ParseInLocation("2006-01-02 15:04", in.Date+" "+in.End, ist)
	if err1 != nil || err2 != nil {
		return 0, bad("give the date, start and end time")
	}
	if !to.After(from) {
		to = to.AddDate(0, 0, 1)
	}
	switch now := s.now(); {
	case to.Sub(from) < time.Hour || to.Sub(from) > 12*time.Hour:
		return 0, bad("a shift is 1 to 12 hours long")
	case !from.After(now):
		return 0, bad("the shift must start later than now")
	case from.After(now.AddDate(0, 2, 0)):
		return 0, bad("open shifts at most two months ahead")
	case in.Days < 1 || in.Days > 14:
		return 0, bad("repeat on 1 to 14 days")
	case in.Seats < 1 || in.Seats > 500:
		return 0, bad("riders needed must be 1 to 500")
	case in.BonusPaise < 0 || in.BonusPaise > 200000:
		return 0, bad("the bonus must be ₹0 to ₹2,000")
	}
	starts := make([]time.Time, in.Days)
	for i := range starts {
		starts[i] = from.AddDate(0, 0, i)
	}
	rows, err := s.q.CreateShifts(ctx, dispatchdb.CreateShiftsParams{ZoneID: nullZone(in.ZoneID), Starts: starts, Minutes: int32(to.Sub(from).Minutes()),
		Seats: int32(in.Seats), BonusPaise: in.BonusPaise, CreatedBy: by})
	return len(rows), err
}

// AdminShifts lists 14 days of shifts from a date (YYYY-MM-DD; empty is today).
func (s *Service) AdminShifts(ctx context.Context, from string) ([]AdminShift, error) {
	_, since := s.today()
	if from != "" {
		t, err := time.ParseInLocation(time.DateOnly, from, ist)
		if err != nil {
			return nil, bad("from must be a date (YYYY-MM-DD)")
		}
		since = t
	}
	rows, err := s.q.AdminShifts(ctx, dispatchdb.AdminShiftsParams{Since: since, Until: since.AddDate(0, 0, 14)})
	if err != nil {
		return nil, err
	}
	out := make([]AdminShift, len(rows))
	for i, r := range rows {
		out[i] = AdminShift{ID: r.ID, ZoneID: zonePtr(r.ZoneID), StartsAt: r.StartsAt, EndsAt: r.EndsAt, Seats: r.Seats, BonusPaise: r.BonusPaise,
			CancelledAt: r.CancelledAt, Booked: r.Booked, Attended: r.Attended, Missed: r.Missed}
	}
	return out, nil
}

// ShiftRider is one booking on a shift.
type ShiftRider struct {
	RiderID       uuid.UUID  `json:"rider_id"`
	Name          string     `json:"name"`
	Status        string     `json:"status"`
	OnlineMinutes int        `json:"online_minutes"`
	LastSeenAt    *time.Time `json:"last_seen_at,omitempty"`
	BonusPaise    int64      `json:"bonus_paise"`
}

// ShiftRiders lists who booked a shift and how it went.
func (s *Service) ShiftRiders(ctx context.Context, id uuid.UUID) ([]ShiftRider, error) {
	rows, err := s.q.ShiftRiders(ctx, id)
	if err != nil {
		return nil, err
	}
	out := make([]ShiftRider, len(rows))
	for i, r := range rows {
		out[i] = ShiftRider{RiderID: r.RiderID, Name: r.Name, Status: r.Status, OnlineMinutes: int(r.OnlineSeconds / 60), LastSeenAt: r.LastSeenAt, BonusPaise: r.BonusPaise}
	}
	return out, nil
}

// CancelShift calls a shift off before it starts and tells who booked it.
func (s *Service) CancelShift(ctx context.Context, id uuid.UUID) error {
	now := s.now()
	return pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		q := s.q.WithTx(tx)
		sh, err := q.CancelShift(ctx, dispatchdb.CancelShiftParams{ID: id, Now: now})
		if errors.Is(err, pgx.ErrNoRows) {
			return errShiftOver
		}
		if err != nil {
			return err
		}
		booked, err := q.CancelShiftBookings(ctx, id)
		if err != nil {
			return err
		}
		for _, b := range booked {
			if err := shiftNews(ctx, q, ShiftNews{Reason: "cancelled", Ref: b.ID, RiderID: b.RiderID, StartsAt: sh.StartsAt, EndsAt: sh.EndsAt, At: now}); err != nil {
				return err
			}
		}
		return nil
	})
}

// BoostReasons are the reasons a rider can be shown for extra pay.
var BoostReasons = []string{"rain", "demand", "late_night", "festival"}

// BoostInput switches extra pay on for a zone (nil: everywhere).
type BoostInput struct {
	ZoneID     *uuid.UUID `json:"zone_id"`
	Reason     string     `json:"reason"`
	ExtraPaise int64      `json:"extra_paise"`
	Hours      int        `json:"hours"` // ends by itself
}

// Boosts lists what is on now.
func (s *Service) Boosts(ctx context.Context) ([]Boost, error) {
	rows, err := s.q.ActiveBoosts(ctx, s.now())
	if err != nil {
		return nil, err
	}
	out := make([]Boost, len(rows))
	for i, r := range rows {
		out[i] = boostOf(r)
	}
	return out, nil
}

// StartBoost switches extra pay on, replacing what was on for the same zone.
func (s *Service) StartBoost(ctx context.Context, in BoostInput, by uuid.UUID) (*Boost, error) {
	switch {
	case !slices.Contains(BoostReasons, in.Reason):
		return nil, bad("pick why: rain, demand, late_night or festival")
	case in.ExtraPaise < 100 || in.ExtraPaise > 10000:
		return nil, bad("extra pay must be ₹1 to ₹100 per trip")
	case in.Hours < 1 || in.Hours > 12:
		return nil, bad("it can stay on for 1 to 12 hours")
	}
	now := s.now()
	var row dispatchdb.DispatchBoost
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		q := s.q.WithTx(tx)
		if _, err := q.EndBoosts(ctx, dispatchdb.EndBoostsParams{Now: now, ZoneID: nullZone(in.ZoneID)}); err != nil {
			return err
		}
		var err error
		row, err = q.StartBoost(ctx, dispatchdb.StartBoostParams{ZoneID: nullZone(in.ZoneID), Reason: in.Reason, ExtraPaise: in.ExtraPaise,
			StartsAt: now, EndsAt: now.Add(time.Duration(in.Hours) * time.Hour), CreatedBy: nullID(by)})
		return err
	})
	if err != nil {
		return nil, err
	}
	b := boostOf(row)
	return &b, nil
}

// StopBoost switches a zone's extra pay off. Trips already offered keep it.
func (s *Service) StopBoost(ctx context.Context, zone *uuid.UUID) error {
	_, err := s.q.EndBoosts(ctx, dispatchdb.EndBoostsParams{Now: s.now(), ZoneID: nullZone(zone)})
	return err
}

// ---------- HTTP ----------

func (h *Handler) riderShifts(w http.ResponseWriter, r *http.Request) {
	out, err := h.svc.ShiftsFor(r.Context(), rider(r))
	h.reply(w, out, err)
}

func (h *Handler) bookShift(w http.ResponseWriter, r *http.Request) {
	if id, ok := pathID(w, r, "id"); ok {
		out, err := h.svc.BookShift(r.Context(), rider(r), id)
		h.reply(w, out, err)
	}
}

func (h *Handler) cancelBooking(w http.ResponseWriter, r *http.Request) {
	if id, ok := pathID(w, r, "id"); ok {
		out, err := h.svc.CancelBooking(r.Context(), rider(r), id)
		h.reply(w, out, err)
	}
}

func (h *Handler) adminShifts(w http.ResponseWriter, r *http.Request) {
	out, err := h.svc.AdminShifts(r.Context(), r.URL.Query().Get("from"))
	h.reply(w, map[string]any{"shifts": out}, err)
}

func (h *Handler) createShifts(w http.ResponseWriter, r *http.Request) {
	var in ShiftInput
	if decode(w, r, &in) {
		n, err := h.svc.CreateShifts(r.Context(), in, rider(r))
		h.reply(w, map[string]any{"created": n}, err)
	}
}

func (h *Handler) shiftRiders(w http.ResponseWriter, r *http.Request) {
	if id, ok := pathID(w, r, "id"); ok {
		out, err := h.svc.ShiftRiders(r.Context(), id)
		h.reply(w, map[string]any{"riders": out}, err)
	}
}

func (h *Handler) cancelShift(w http.ResponseWriter, r *http.Request) {
	if id, ok := pathID(w, r, "id"); ok {
		if err := h.svc.CancelShift(r.Context(), id); err != nil {
			h.fail(w, err)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	}
}

func (h *Handler) boosts(w http.ResponseWriter, r *http.Request) {
	out, err := h.svc.Boosts(r.Context())
	h.reply(w, map[string]any{"boosts": out}, err)
}

func (h *Handler) startBoost(w http.ResponseWriter, r *http.Request) {
	var in BoostInput
	if decode(w, r, &in) {
		out, err := h.svc.StartBoost(r.Context(), in, rider(r))
		h.reply(w, out, err)
	}
}

func (h *Handler) stopBoost(w http.ResponseWriter, r *http.Request) {
	var zone *uuid.UUID
	if z := r.URL.Query().Get("zone_id"); z != "" {
		id, err := uuid.Parse(z)
		if err != nil {
			h.fail(w, bad("zone_id must be a UUID, got "+strconv.Quote(z)))
			return
		}
		zone = &id
	}
	if err := h.svc.StopBoost(r.Context(), zone); err != nil {
		h.fail(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
