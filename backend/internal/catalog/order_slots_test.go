package catalog

import (
	"testing"
	"time"
)

func TestOrderSlots(t *testing.T) {
	var hours []Slot
	for d := 0; d < 7; d++ {
		hours = append(hours, Slot{d, "11:00", "15:00"}, Slot{d, "19:00", "23:00"})
	}
	first := func(now string, lead int) string {
		s := OrderSlots(hours, lead, at(now))
		if len(s) == 0 {
			return ""
		}
		return s[0].Start.In(Kolkata).Format("2006-01-02 15:04")
	}
	// 45 minutes to cook and travel, 10 to accept.
	for _, c := range [][2]string{
		{"2027-01-03 09:00", "2027-01-03 12:00"}, // the kitchen starts at 11:00, so 11:45 is the earliest
		{"2027-01-03 12:00", "2027-01-03 13:00"}, // 12:55 rounds up
		{"2027-01-03 14:20", "2027-01-03 15:30"}, // started before closing at 15:00
		{"2027-01-03 14:50", "2027-01-03 20:00"}, // next opening is dinner
		{"2027-01-03 23:30", "2027-01-04 12:00"}, // tomorrow
	} {
		if got := first(c[0], 45); got != c[1] {
			t.Errorf("at %s: first slot %s, want %s", c[0], got, c[1])
		}
	}
	all := OrderSlots(hours, 45, at("2027-01-03 09:00"))
	last := all[len(all)-1]
	if got := last.Start.In(Kolkata).Format("2006-01-02 15:04"); got != "2027-01-05 23:30" {
		t.Errorf("last slot %s", got)
	}
	if last.End.Sub(last.Start) != 30*time.Minute {
		t.Error("slots last half an hour")
	}
	if n := len(OrderSlots(nil, 20, at("2027-01-03 00:00"))); n != 3*48-1 {
		t.Errorf("an always-open kitchen has %d slots", n)
	}
}
