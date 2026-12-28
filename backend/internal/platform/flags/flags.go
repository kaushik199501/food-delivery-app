// Package flags decides whether a feature flag is on for one person (#31).
// Flags live in catalog.flags and are served to the apps by catalog at
// GET /v1/flags; any Go service can use On with the same rules.
package flags

import (
	"hash/fnv"
	"slices"

	"github.com/google/uuid"

	"github.com/kaushik199501/food-delivery-app/backend/internal/platform/auth"
)

// Groups a flag can target.
const (
	GroupGuest      = "guest" // not signed in
	GroupCustomer   = "customer"
	GroupRider      = "rider"
	GroupRestaurant = "restaurant"
	GroupStaff      = "staff"
)

// Groups is every group, in the order the admin panel shows them.
var Groups = []string{GroupGuest, GroupCustomer, GroupRider, GroupRestaurant, GroupStaff}

// Flag is one switch. Empty Zones or Groups mean everywhere / everyone.
type Flag struct {
	Key         string      `json:"key"`
	Description string      `json:"description"`
	Enabled     bool        `json:"enabled"`
	Zones       []uuid.UUID `json:"zones"`
	Groups      []string    `json:"groups"`
	Percent     int         `json:"percent"`
}

// Subject is who is asking: their account (uuid.Nil for guests), groups and
// the delivery zone they are in (uuid.Nil when not known or outside zones).
type Subject struct {
	UserID uuid.UUID
	Groups []string
	ZoneID uuid.UUID
}

// SubjectOf builds a subject from a token's claims (nil for a guest).
func SubjectOf(c *auth.Claims, zone uuid.UUID) Subject {
	s := Subject{ZoneID: zone}
	if c == nil {
		s.Groups = []string{GroupGuest}
		return s
	}
	s.UserID, _ = c.UserID()
	add := func(g string) {
		if !slices.Contains(s.Groups, g) {
			s.Groups = append(s.Groups, g)
		}
	}
	for _, r := range c.Roles {
		switch {
		case r.Name == auth.RoleCustomer:
			add(GroupCustomer)
		case r.Name == auth.RoleRider:
			add(GroupRider)
		case r.Name == auth.RoleRestaurantOwner || r.Name == auth.RoleRestaurantStaff:
			add(GroupRestaurant)
		case slices.Contains(auth.StaffRoles, r.Name):
			add(GroupStaff)
		}
	}
	return s
}

// On reports whether f is on for s. A partial rollout is sticky: the same
// person always lands on the same side, and raising the percentage only adds
// people. Guests have no id, so they only see flags at 100%.
func (f Flag) On(s Subject) bool {
	if !f.Enabled {
		return false
	}
	if len(f.Zones) > 0 && !slices.Contains(f.Zones, s.ZoneID) {
		return false
	}
	if len(f.Groups) > 0 && !slices.ContainsFunc(s.Groups, func(g string) bool { return slices.Contains(f.Groups, g) }) {
		return false
	}
	if f.Percent >= 100 {
		return true
	}
	if s.UserID == uuid.Nil || f.Percent <= 0 {
		return false
	}
	return bucket(f.Key, s.UserID) < f.Percent
}

// bucket places a person in 0..99 for one flag.
func bucket(key string, id uuid.UUID) int {
	h := fnv.New32a()
	h.Write([]byte(key))
	h.Write(id[:])
	return int(h.Sum32() % 100)
}
