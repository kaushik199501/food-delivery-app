package catalog

import (
	"fmt"
	"sort"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/kaushik199501/food-delivery-app/backend/internal/catalog/catalogdb"
)

// Kolkata is the time zone opening hours are written in.
var Kolkata = time.FixedZone("IST", 5*3600+1800)

const (
	minutesPerDay  = 24 * 60
	minutesPerWeek = 7 * minutesPerDay
	maxSlotsPerDay = 3
)

// Slot is one opening period, in Kolkata time. Closes before Opens means it
// runs past midnight into the next day.
type Slot struct {
	Day    int    `json:"day"`    // 0 = Sunday … 6 = Saturday
	Opens  string `json:"opens"`  // "HH:MM"
	Closes string `json:"closes"` // "HH:MM"
}

// OpenState says whether a restaurant is open now, and if not, when it opens.
type OpenState struct {
	OpenNow bool       `json:"open_now"`
	OpensAt *time.Time `json:"opens_at,omitempty"` // next opening, when closed
	// AlwaysOpen is true when no hours are set.
	AlwaysOpen bool `json:"always_open"`
}

type span struct{ start, end int } // minutes from Sunday 00:00, end exclusive, end may pass the week

func parseHM(s string) (int, error) {
	t, err := time.Parse("15:04", s)
	if err != nil {
		return 0, fmt.Errorf("time %q must be HH:MM", s)
	}
	return t.Hour()*60 + t.Minute(), nil
}

func spans(slots []Slot) ([]span, error) {
	out := make([]span, 0, len(slots))
	for _, s := range slots {
		if s.Day < 0 || s.Day > 6 {
			return nil, fmt.Errorf("day must be 0 (Sunday) to 6 (Saturday)")
		}
		o, err := parseHM(s.Opens)
		if err != nil {
			return nil, err
		}
		c, err := parseHM(s.Closes)
		if err != nil {
			return nil, err
		}
		if o == c {
			return nil, fmt.Errorf("opening and closing time can't be the same")
		}
		if c < o {
			c += minutesPerDay
		}
		base := s.Day * minutesPerDay
		out = append(out, span{base + o, base + c})
	}
	return out, nil
}

// ValidateSlots checks a week of hours: real times, at most 3 slots a day, no overlaps.
func ValidateSlots(slots []Slot) error {
	sp, err := spans(slots)
	if err != nil {
		return err
	}
	perDay := map[int]int{}
	for _, s := range slots {
		perDay[s.Day]++
		if perDay[s.Day] > maxSlotsPerDay {
			return fmt.Errorf("at most %d opening periods a day", maxSlotsPerDay)
		}
	}
	sort.Slice(sp, func(i, j int) bool { return sp[i].start < sp[j].start })
	for i := range sp {
		next := sp[(i+1)%len(sp)]
		nextStart := next.start
		if i == len(sp)-1 {
			nextStart += minutesPerWeek // Saturday night running into Sunday
		}
		if len(sp) > 1 && sp[i].end > nextStart {
			return fmt.Errorf("opening periods overlap")
		}
	}
	return nil
}

// OpenAt works out whether slots are open at t and when they next open.
// Invalid slots count as closed rather than failing a page.
func OpenAt(slots []Slot, t time.Time) OpenState {
	if len(slots) == 0 {
		return OpenState{OpenNow: true, AlwaysOpen: true}
	}
	sp, err := spans(slots)
	if err != nil {
		return OpenState{}
	}
	lt := t.In(Kolkata)
	m := int(lt.Weekday())*minutesPerDay + lt.Hour()*60 + lt.Minute()
	best := -1
	for _, s := range sp {
		// Also check last week's slot that runs past Sunday midnight.
		if (m >= s.start && m < s.end) || (m+minutesPerWeek >= s.start && m+minutesPerWeek < s.end) {
			return OpenState{OpenNow: true}
		}
		wait := (s.start - m + minutesPerWeek) % minutesPerWeek
		if best < 0 || wait < best {
			best = wait
		}
	}
	day := time.Date(lt.Year(), lt.Month(), lt.Day(), lt.Hour(), lt.Minute(), 0, 0, Kolkata)
	at := day.Add(time.Duration(best) * time.Minute)
	return OpenState{OpensAt: &at}
}

func slotsFromRows(rows []catalogdb.CatalogRestaurantHour) map[uuid.UUID][]Slot {
	out := map[uuid.UUID][]Slot{}
	for _, r := range rows {
		out[r.RestaurantID] = append(out[r.RestaurantID], Slot{Day: int(r.DayOfWeek), Opens: hm(r.Opens), Closes: hm(r.Closes)})
	}
	return out
}

func hm(t pgtype.Time) string {
	m := t.Microseconds / 60e6
	return fmt.Sprintf("%02d:%02d", m/60, m%60)
}

func pgTime(s string) pgtype.Time {
	m, _ := parseHM(s)
	return pgtype.Time{Microseconds: int64(m) * 60e6, Valid: true}
}
