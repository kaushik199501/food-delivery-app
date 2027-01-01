package dispatch

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"

	"github.com/kaushik199501/food-delivery-app/backend/internal/dispatch/dispatchdb"
	"github.com/kaushik199501/food-delivery-app/backend/internal/platform/auth"
	"github.com/kaushik199501/food-delivery-app/backend/internal/platform/geo"
	"github.com/kaushik199501/food-delivery-app/backend/internal/platform/httpx"
	"github.com/kaushik199501/food-delivery-app/backend/internal/platform/people"
)

// False positions (#53). A position from a fake GPS app is refused. A jump no
// vehicle can make is let through, since phones do lose themselves between
// tall buildings, but both are counted on a case. With enough of them ops sees
// the rider in the queue and decides; no rider is blocked by a rule.

var (
	errFakeGPS       = &Error{http.StatusForbidden, "fake_location", "turn off the app that changes your location, then go online again", nil}
	errRiskClosed    = &Error{http.StatusConflict, "already_closed", "this case is already closed", nil}
	errNoRiskNote    = &Error{http.StatusBadRequest, "invalid_request", "the note is longer than 300 characters", nil}
	errRiderNotFound = &Error{http.StatusNotFound, "not_found", "no such rider", nil}
)

// SetPeople connects identity, to block and unblock riders.
func (s *Service) SetPeople(p people.Directory) { s.people = p }

// checkFix counts false-looking positions and refuses fake ones.
func (s *Service) checkFix(ctx context.Context, rider uuid.UUID, lat, lng float64, mocked bool) error {
	rules, at := s.RiderRules(ctx), s.now()
	flag := dispatchdb.FlagLocationParams{RiderID: rider, At: at}
	if mocked {
		flag.Mocked = 1
	} else {
		was, err := s.fleet.SwapFix(ctx, rider, Fix{Lat: lat, Lng: lng, At: at})
		if err != nil {
			return err
		}
		if was != nil {
			if kmh := speedKmh(*was, Fix{Lat: lat, Lng: lng, At: at}); kmh > rules.MaxSpeedKmh {
				flag.Jumps, flag.WorstKmh = 1, int32(min(kmh, 9999))
			}
		}
	}
	if flag.Mocked+flag.Jumps == 0 {
		return nil
	}
	if err := s.q.FlagLocation(ctx, flag); err != nil {
		return err
	}
	if mocked && rules.RefuseFakeGPS {
		return errFakeGPS
	}
	return nil
}

// speedKmh between two positions. Under 1 km it is 0: that is GPS noise. Two
// reports close together count as 10 seconds apart, for the same reason.
func speedKmh(a, b Fix) int {
	m := geo.DistanceM(a.Lat, a.Lng, b.Lat, b.Lng)
	if m < 1000 {
		return 0
	}
	sec := max(b.At.Sub(a.At).Seconds(), 10)
	return int(float64(m) / sec * 3.6)
}

// RiderRisk is a rider in the queue.
type RiderRisk struct {
	ID        uuid.UUID  `json:"id"`
	RiderID   uuid.UUID  `json:"rider_id"`
	Name      string     `json:"name"`
	Phone     string     `json:"phone"`
	Level     string     `json:"level"`
	Blocked   bool       `json:"blocked"`
	Mocked    int32      `json:"mocked"` // positions from a fake GPS app
	Jumps     int32      `json:"jumps"`  // moves no vehicle can make
	WorstKmh  int32      `json:"worst_kmh"`
	FirstAt   time.Time  `json:"first_at"`
	LastAt    time.Time  `json:"last_at"`
	Status    string     `json:"status"`
	Note      string     `json:"note,omitempty"`
	DecidedAt *time.Time `json:"decided_at,omitempty"`
}

// RiskCases is a page of the queue, latest sign first.
func (s *Service) RiskCases(ctx context.Context, status string, p httpx.Page) ([]RiderRisk, bool, error) {
	rows, err := s.q.ListRiderRisk(ctx, dispatchdb.ListRiderRiskParams{Status: status, Signs: int32(s.RiderRules(ctx).RiskSigns), Lim: int32(p.Limit + 1), Off: int32(p.Offset)})
	if err != nil {
		return nil, false, err
	}
	rows, more := httpx.Trim(rows, p)
	ids := make([]uuid.UUID, len(rows))
	for i, r := range rows {
		ids[i] = r.RiderID
	}
	var who map[uuid.UUID]people.Person
	if s.people != nil && len(ids) > 0 {
		if who, err = s.people.Look(ctx, ids); err != nil {
			return nil, false, err
		}
	}
	out := make([]RiderRisk, len(rows))
	for i, r := range rows {
		out[i] = RiderRisk{ID: r.ID, RiderID: r.RiderID, Name: r.FullName, Phone: who[r.RiderID].Phone, Level: r.Level,
			Blocked: who[r.RiderID].Status == "disabled", Mocked: r.Mocked, Jumps: r.Jumps, WorstKmh: r.WorstKmh,
			FirstAt: r.FirstAt, LastAt: r.LastAt, Status: r.Status, Note: r.Note, DecidedAt: r.DecidedAt}
	}
	return out, more, nil
}

// CloseRisk says a person has dealt with a case. New signs open a new one.
func (s *Service) CloseRisk(ctx context.Context, id uuid.UUID, note string, by uuid.UUID) error {
	if len(note) > 300 {
		return errNoRiskNote
	}
	n, err := s.q.CloseRiderRisk(ctx, dispatchdb.CloseRiderRiskParams{ID: id, Note: strings.TrimSpace(note), DecidedBy: nullID(by)})
	if err == nil && n == 0 {
		return errRiskClosed
	}
	return err
}

// SetRiderBlocked stops a rider signing in and takes them offline, or lets
// them back. A rider on a trip can finish it while their token lasts.
func (s *Service) SetRiderBlocked(ctx context.Context, rider uuid.UUID, blocked bool) error {
	if s.people == nil {
		return errors.New("dispatch: identity isn't connected")
	}
	if ok, err := s.q.IsRider(ctx, rider); err != nil {
		return err
	} else if !ok {
		return errRiderNotFound
	}
	if err := s.people.SetBlocked(ctx, rider, blocked); errors.Is(err, people.ErrNotFound) {
		return errRiderNotFound
	} else if err != nil {
		return fmt.Errorf("dispatch: block: %w", err)
	}
	if !blocked {
		return nil
	}
	return s.fleet.Offline(ctx, rider)
}

// ---------- HTTP ----------

func (h *Handler) riskRoutes(r chi.Router) {
	r.Get("/v1/dispatch/admin/risk", h.riskCases)
	r.Post("/v1/dispatch/admin/risk/{id}/close", h.closeRisk)
	r.Put("/v1/dispatch/admin/risk/riders/{riderID}", h.setRiderBlocked)
}

func (h *Handler) riskCases(w http.ResponseWriter, r *http.Request) {
	p, ok := httpx.ReadPage(w, r)
	if !ok {
		return
	}
	status := r.URL.Query().Get("status")
	if status == "" {
		status = "open"
	}
	out, more, err := h.svc.RiskCases(r.Context(), status, p)
	h.reply(w, map[string]any{"cases": out, "has_more": more}, err)
}

func (h *Handler) closeRisk(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r, "id")
	if !ok {
		return
	}
	var in struct {
		Note string `json:"note"`
	}
	if !decode(w, r, &in) {
		return
	}
	c, _ := auth.FromContext(r.Context())
	by, _ := c.UserID()
	h.reply(w, map[string]string{"status": "closed"}, h.svc.CloseRisk(r.Context(), id, in.Note, by))
}

func (h *Handler) setRiderBlocked(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r, "riderID")
	if !ok {
		return
	}
	var in struct {
		Blocked bool `json:"blocked"`
	}
	if !decode(w, r, &in) {
		return
	}
	h.reply(w, map[string]bool{"blocked": in.Blocked}, h.svc.SetRiderBlocked(r.Context(), id, in.Blocked))
}
