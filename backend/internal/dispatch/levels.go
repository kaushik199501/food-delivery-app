package dispatch

import (
	"context"
	"encoding/json"
	"errors"
	"math"
	"net/http"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/kaushik199501/food-delivery-app/backend/internal/dispatch/dispatchdb"
	"github.com/kaushik199501/food-delivery-app/backend/internal/platform/httpx"
	"github.com/kaushik199501/food-delivery-app/backend/internal/platform/settings"
)

// Rider levels (#51).
//
// Bronze, silver and gold come from four numbers over the last four weeks:
// trips finished, the customers' stars, offers accepted and trips finished
// after accepting. A rider moves up as soon as the numbers are there and moves
// down only on a Monday, so a bad day never costs a level at once. A higher
// level books shifts earlier and earns more on daily bonuses. It never changes
// which orders a rider is offered.

// Levels, lowest first.
const (
	LevelBronze = "bronze"
	LevelSilver = "silver"
	LevelGold   = "gold"
)

const (
	levelDays       = 28
	levelMinRatings = 5  // fewer ratings than this don't count against a rider
	levelMinOffers  = 10 // nor do fewer offers
)

// TopicLevel tells notify that a rider's level changed.
const TopicLevel = "dispatch.level"

// LevelNews is one change of level.
type LevelNews struct {
	RiderID uuid.UUID `json:"rider_id"`
	Level   string    `json:"level"`
	Up      bool      `json:"up"`
	At      time.Time `json:"at"`
}

func levelRank(l string) int {
	switch l {
	case LevelGold:
		return 2
	case LevelSilver:
		return 1
	}
	return 0
}

// LevelRules are the admin-editable targets and rewards (key "rider_levels").
type LevelRules struct {
	SilverTrips         int     `json:"silver_trips"`
	SilverRating        float64 `json:"silver_rating"`
	SilverAcceptancePct int     `json:"silver_acceptance_pct"`
	SilverCompletionPct int     `json:"silver_completion_pct"`
	SilverEarlyDays     int     `json:"silver_early_days"` // shifts open this much sooner
	SilverBonusPct      int     `json:"silver_bonus_pct"`  // more on daily bonuses
	GoldTrips           int     `json:"gold_trips"`
	GoldRating          float64 `json:"gold_rating"`
	GoldAcceptancePct   int     `json:"gold_acceptance_pct"`
	GoldCompletionPct   int     `json:"gold_completion_pct"`
	GoldEarlyDays       int     `json:"gold_early_days"`
	GoldBonusPct        int     `json:"gold_bonus_pct"`
}

// DefaultLevelRules are the launch defaults.
func DefaultLevelRules() LevelRules {
	return LevelRules{
		SilverTrips: 60, SilverRating: 4.4, SilverAcceptancePct: 60, SilverCompletionPct: 95, SilverEarlyDays: 1, SilverBonusPct: 10,
		GoldTrips: 150, GoldRating: 4.7, GoldAcceptancePct: 75, GoldCompletionPct: 98, GoldEarlyDays: 2, GoldBonusPct: 20,
	}
}

// Validate keeps admin edits sane: gold never asks for less, or gives less, than silver.
func (r LevelRules) Validate() error {
	s, g := r.Goal(LevelSilver), r.Goal(LevelGold)
	for _, l := range []LevelGoal{s, g} {
		switch {
		case l.Trips < 1 || l.Trips > 2000:
			return errors.New("trips must be 1 to 2000")
		case l.Rating < 1 || l.Rating > 5:
			return errors.New("the rating must be 1 to 5")
		case l.AcceptancePct < 0 || l.AcceptancePct > 100 || l.CompletionPct < 0 || l.CompletionPct > 100:
			return errors.New("percentages must be 0 to 100")
		case l.EarlyDays < 0 || l.EarlyDays > 7:
			return errors.New("shifts can open 0 to 7 days sooner")
		case l.BonusPct < 0 || l.BonusPct > 100:
			return errors.New("the extra on bonuses must be 0 to 100%")
		}
	}
	if g.Trips < s.Trips || g.Rating < s.Rating || g.AcceptancePct < s.AcceptancePct || g.CompletionPct < s.CompletionPct {
		return errors.New("gold can't ask for less than silver")
	}
	if g.EarlyDays < s.EarlyDays || g.BonusPct < s.BonusPct {
		return errors.New("gold can't give less than silver")
	}
	return nil
}

// LevelGoal is what a level asks for and gives.
type LevelGoal struct {
	Trips         int     `json:"trips"`
	Rating        float64 `json:"rating"`
	AcceptancePct int     `json:"acceptance_pct"`
	CompletionPct int     `json:"completion_pct"`
	EarlyDays     int     `json:"early_days"`
	BonusPct      int     `json:"bonus_pct"`
}

// Goal of a level; bronze asks for and gives nothing.
func (r LevelRules) Goal(level string) LevelGoal {
	switch level {
	case LevelSilver:
		return LevelGoal{r.SilverTrips, r.SilverRating, r.SilverAcceptancePct, r.SilverCompletionPct, r.SilverEarlyDays, r.SilverBonusPct}
	case LevelGold:
		return LevelGoal{r.GoldTrips, r.GoldRating, r.GoldAcceptancePct, r.GoldCompletionPct, r.GoldEarlyDays, r.GoldBonusPct}
	}
	return LevelGoal{}
}

// LevelStats are a rider's last four weeks. A nil number is too young to
// judge, and never holds a rider back.
type LevelStats struct {
	Trips         int      `json:"trips"`
	Rating        *float64 `json:"rating,omitempty"`
	AcceptancePct *int     `json:"acceptance_pct,omitempty"`
	CompletionPct *int     `json:"completion_pct,omitempty"`
}

func statsOf(trips, ratings, accepted, refused, takenAway int32, rating float64) LevelStats {
	out := LevelStats{Trips: int(trips)}
	if ratings >= levelMinRatings {
		v := math.Round(rating*10) / 10
		out.Rating = &v
	}
	// A trip ops took away was accepted first.
	if n := accepted + refused + takenAway; n >= levelMinOffers {
		v := int(math.Round(100 * float64(accepted+takenAway) / float64(n)))
		out.AcceptancePct = &v
	}
	if n := trips + takenAway; n > 0 {
		v := int(math.Round(100 * float64(trips) / float64(n)))
		out.CompletionPct = &v
	}
	return out
}

func (g LevelGoal) metBy(s LevelStats) bool {
	return s.Trips >= g.Trips && (s.Rating == nil || *s.Rating >= g.Rating) &&
		(s.AcceptancePct == nil || *s.AcceptancePct >= g.AcceptancePct) && (s.CompletionPct == nil || *s.CompletionPct >= g.CompletionPct)
}

// Level these numbers earn.
func (r LevelRules) Level(s LevelStats) string {
	for _, l := range []string{LevelGold, LevelSilver} {
		if r.Goal(l).metBy(s) {
			return l
		}
	}
	return LevelBronze
}

// withBonus adds a level's extra to a daily bonus, in whole rupees.
func withBonus(paise int64, pct int) int64 {
	return paise + (paise*int64(pct)/100+50)/100*100
}

// LevelRules in force now.
func (s *Service) LevelRules(ctx context.Context) LevelRules { return s.levels.Get(ctx) }

// SetLevelRules saves an admin's change.
func (s *Service) SetLevelRules(ctx context.Context, v LevelRules, by uuid.UUID) error {
	err := s.levels.Put(ctx, v, by)
	if errors.Is(err, settings.ErrInvalid) {
		return bad(strings.TrimPrefix(err.Error(), settings.ErrInvalid.Error()+": "))
	}
	return err
}

// RiderLevel is the level screen.
type RiderLevel struct {
	Level    string     `json:"level"`
	Heading  string     `json:"heading"`   // what today's numbers earn: the level from review_on if nothing changes
	ReviewOn string     `json:"review_on"` // the next Monday, YYYY-MM-DD
	Days     int        `json:"days"`
	Stats    LevelStats `json:"stats"`
	Silver   LevelGoal  `json:"silver"`
	Gold     LevelGoal  `json:"gold"`
}

func (s *Service) levelSince() time.Time { return s.now().AddDate(0, 0, -levelDays) }

// monday of this week in India.
func (s *Service) monday() time.Time {
	d, _ := s.today()
	return d.Time.AddDate(0, 0, -((int(d.Time.Weekday()) + 6) % 7))
}

// LevelFor is a rider's level with the numbers behind it.
func (s *Service) LevelFor(ctx context.Context, riderID uuid.UUID) (*RiderLevel, error) {
	since := s.levelSince()
	st, err := s.q.RiderStats(ctx, dispatchdb.RiderStatsParams{RiderID: nullID(riderID), Since: &since})
	if err != nil {
		return nil, err
	}
	rules := s.LevelRules(ctx)
	out := &RiderLevel{Level: LevelBronze, ReviewOn: s.monday().AddDate(0, 0, 7).Format(time.DateOnly), Days: levelDays,
		Stats:  statsOf(st.Trips, st.Ratings, st.Accepted, st.Refused, st.TakenAway, st.Rating),
		Silver: rules.Goal(LevelSilver), Gold: rules.Goal(LevelGold)}
	out.Heading = rules.Level(out.Stats)
	if r, err := s.q.GetRider(ctx, riderID); err == nil {
		out.Level = r.Level
	} else if !errors.Is(err, pgx.ErrNoRows) {
		return nil, err
	}
	return out, nil
}

// HandleRated keeps a delivery's stars from an order.rated event.
func (s *Service) HandleRated(ctx context.Context, value []byte) error {
	var e struct {
		OrderID       uuid.UUID     `json:"order_id"`
		RiderID       uuid.NullUUID `json:"rider_id"`
		DeliveryStars int16         `json:"delivery_stars"`
	}
	if err := json.Unmarshal(value, &e); err != nil {
		s.log.Warn("dispatch: bad rating event", "err", err)
		return nil
	}
	if !e.RiderID.Valid || e.DeliveryStars < 1 || e.DeliveryStars > 5 {
		return nil // rated the food only
	}
	return s.q.SetJobStars(ctx, dispatchdb.SetJobStarsParams{Stars: pgtype.Int2{Int16: e.DeliveryStars, Valid: true}, OrderID: e.OrderID, RiderID: e.RiderID})
}

// RunLevels moves riders up and down, every tick.
func (s *Service) RunLevels(ctx context.Context, tick time.Duration) {
	t := time.NewTicker(tick)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			if err := s.ReviewLevels(ctx); err != nil && ctx.Err() == nil {
				s.log.Error("dispatch: levels failed", "err", err)
			}
		}
	}
}

// ReviewLevels is one pass: up whenever earned, down only in the first pass
// of a week. Two instances can run it at once: a level changes once.
func (s *Service) ReviewLevels(ctx context.Context) error {
	rules, monday, now, since := s.LevelRules(ctx), s.monday(), s.now(), s.levelSince()
	return pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		q := s.q.WithTx(tx)
		rows, err := q.AllRiderStats(ctx, &since)
		if err != nil {
			return err
		}
		for _, r := range rows {
			to := rules.Level(statsOf(r.Trips, r.Ratings, r.Accepted, r.Refused, r.TakenAway, r.Rating))
			up := levelRank(to) > levelRank(r.Level)
			if to == r.Level || (!up && !r.LevelReviewed.Time.Before(monday)) {
				continue
			}
			n, err := q.SetRiderLevel(ctx, dispatchdb.SetRiderLevelParams{Level: to, RiderID: r.RiderID, OldLevel: r.Level})
			if err != nil {
				return err
			}
			if n == 0 {
				continue
			}
			b, err := json.Marshal(LevelNews{RiderID: r.RiderID, Level: to, Up: up, At: now})
			if err != nil {
				return err
			}
			if err := q.InsertOutbox(ctx, dispatchdb.InsertOutboxParams{Topic: TopicLevel, Key: r.RiderID.String(), Payload: b}); err != nil {
				return err
			}
		}
		return q.MarkLevelsReviewed(ctx, day(monday))
	})
}

// ---------- HTTP ----------

func (h *Handler) riderLevel(w http.ResponseWriter, r *http.Request) {
	out, err := h.svc.LevelFor(r.Context(), rider(r))
	h.reply(w, out, err)
}

func (h *Handler) getLevelRules(w http.ResponseWriter, r *http.Request) {
	httpx.JSON(w, http.StatusOK, h.svc.LevelRules(r.Context()))
}

func (h *Handler) putLevelRules(w http.ResponseWriter, r *http.Request) {
	v := h.svc.LevelRules(r.Context())
	if !decode(w, r, &v) {
		return
	}
	if err := h.svc.SetLevelRules(r.Context(), v, staff(r)); err != nil {
		h.fail(w, err)
		return
	}
	httpx.JSON(w, http.StatusOK, h.svc.LevelRules(r.Context()))
}
