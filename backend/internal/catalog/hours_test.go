package catalog

import (
	"testing"
	"time"
)

func at(s string) time.Time {
	t, err := time.ParseInLocation("2006-01-02 15:04", s, Kolkata)
	if err != nil {
		panic(err)
	}
	return t
}

func TestOpenAt(t *testing.T) {
	// 2027-01-03 is a Sunday.
	lunchDinner := []Slot{}
	for d := 0; d < 7; d++ {
		lunchDinner = append(lunchDinner, Slot{d, "11:00", "15:00"}, Slot{d, "19:00", "23:00"})
	}
	late := []Slot{{5, "18:00", "02:00"}, {6, "18:00", "02:00"}} // Fri, Sat nights
	cases := []struct {
		name    string
		slots   []Slot
		now     string
		open    bool
		opensAt string
	}{
		{"no hours = always open", nil, "2027-01-03 04:00", true, ""},
		{"lunch", lunchDinner, "2027-01-03 12:30", true, ""},
		{"between", lunchDinner, "2027-01-03 16:00", false, "2027-01-03 19:00"},
		{"closing minute is closed", lunchDinner, "2027-01-03 23:00", false, "2027-01-04 11:00"},
		{"early morning", lunchDinner, "2027-01-04 08:10", false, "2027-01-04 11:00"},
		{"Friday night past midnight", late, "2027-01-09 01:30", true, ""},
		{"Saturday night into Sunday", late, "2027-01-10 01:59", true, ""},
		{"Sunday after the late slot", late, "2027-01-10 02:00", false, "2027-01-15 18:00"},
	}
	for _, c := range cases {
		got := OpenAt(c.slots, at(c.now))
		if got.OpenNow != c.open {
			t.Errorf("%s: open=%v, want %v", c.name, got.OpenNow, c.open)
			continue
		}
		if c.opensAt != "" && (got.OpensAt == nil || !got.OpensAt.Equal(at(c.opensAt))) {
			t.Errorf("%s: opens at %v, want %s", c.name, got.OpensAt, c.opensAt)
		}
	}
}

func TestValidateSlots(t *testing.T) {
	if err := ValidateSlots([]Slot{{1, "11:00", "15:00"}, {1, "19:00", "02:00"}, {2, "11:00", "15:00"}}); err != nil {
		t.Fatal(err)
	}
	bad := map[string][]Slot{
		"overlap":       {{1, "11:00", "15:00"}, {1, "14:00", "16:00"}},
		"night overlap": {{1, "20:00", "03:00"}, {2, "02:00", "05:00"}},
		"week wrap":     {{6, "20:00", "03:00"}, {0, "01:00", "05:00"}},
		"same":          {{1, "11:00", "11:00"}},
		"bad time":      {{1, "25:00", "11:00"}},
		"bad day":       {{7, "10:00", "11:00"}},
		"too many":      {{1, "01:00", "02:00"}, {1, "03:00", "04:00"}, {1, "05:00", "06:00"}, {1, "07:00", "08:00"}},
	}
	for name, s := range bad {
		if ValidateSlots(s) == nil {
			t.Errorf("%s: want an error", name)
		}
	}
}
