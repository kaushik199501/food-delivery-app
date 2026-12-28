package flags

import (
	"testing"

	"github.com/google/uuid"

	"github.com/kaushik199501/food-delivery-app/backend/internal/platform/auth"
)

func TestOn(t *testing.T) {
	zone, other := uuid.New(), uuid.New()
	cust := SubjectOf(&auth.Claims{Roles: []auth.Role{{Name: auth.RoleCustomer}}}, zone)
	cust.UserID = uuid.New()
	guest := SubjectOf(nil, zone)
	staff := SubjectOf(&auth.Claims{Roles: []auth.Role{{Name: auth.RoleStaffOps}}}, uuid.Nil)
	if len(staff.Groups) != 1 || staff.Groups[0] != GroupStaff || guest.Groups[0] != GroupGuest {
		t.Fatalf("groups: staff %v guest %v", staff.Groups, guest.Groups)
	}
	cases := []struct {
		name string
		f    Flag
		s    Subject
		want bool
	}{
		{"off", Flag{Percent: 100}, cust, false},
		{"everyone", Flag{Enabled: true, Percent: 100}, guest, true},
		{"zone match", Flag{Enabled: true, Percent: 100, Zones: []uuid.UUID{zone}}, cust, true},
		{"other zone", Flag{Enabled: true, Percent: 100, Zones: []uuid.UUID{other}}, cust, false},
		{"group miss", Flag{Enabled: true, Percent: 100, Groups: []string{GroupRider}}, cust, false},
		{"group hit", Flag{Enabled: true, Percent: 100, Groups: []string{GroupRider, GroupCustomer}}, cust, true},
		{"guest at 50%", Flag{Enabled: true, Percent: 50}, guest, false},
		{"zero percent", Flag{Enabled: true, Percent: 0}, cust, false},
	}
	for _, c := range cases {
		if got := c.f.On(c.s); got != c.want {
			t.Errorf("%s: got %v", c.name, got)
		}
	}
	// A 30% rollout lands near 30% and only grows when raised.
	on30, on60 := 0, 0
	for range 2000 {
		s := Subject{UserID: uuid.New(), Groups: []string{GroupCustomer}}
		a := Flag{Key: "x", Enabled: true, Percent: 30}.On(s)
		b := Flag{Key: "x", Enabled: true, Percent: 60}.On(s)
		if a && !b {
			t.Fatal("raising the rollout turned someone off")
		}
		if a {
			on30++
		}
		if b {
			on60++
		}
	}
	if on30 < 500 || on30 > 700 || on60 < 1100 || on60 > 1300 {
		t.Fatalf("rollout spread: %d at 30%%, %d at 60%% of 2000", on30, on60)
	}
}
