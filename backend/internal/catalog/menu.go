package catalog

import (
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/kaushik199501/food-delivery-app/backend/internal/catalog/catalogdb"
)

// Menu depth (#19): sizes (variants), add-on groups, food marks and serving
// times, and pricing a chosen combination.

// Allergens a dish can be marked with (the common ones on Indian food labels).
var Allergens = []string{"gluten", "dairy", "nuts", "peanuts", "soy", "fish", "shellfish", "sesame", "mustard", "celery", "sulphites"}

var allergenSet = func() map[string]bool {
	m := map[string]bool{}
	for _, a := range Allergens {
		m[a] = true
	}
	return m
}()

// Variant is a size such as Half or Full.
type Variant struct {
	ID         uuid.UUID `json:"id"`
	Name       string    `json:"name"`
	PricePaise int64     `json:"price_paise"`
}

// Addon is one extra.
type Addon struct {
	ID          uuid.UUID `json:"id"`
	Name        string    `json:"name"`
	PricePaise  int64     `json:"price_paise"`
	IsVeg       bool      `json:"is_veg"`
	IsAvailable bool      `json:"is_available"`
}

// AddonGroup is a set of extras with how many may be picked.
type AddonGroup struct {
	ID     uuid.UUID `json:"id"`
	Name   string    `json:"name"`
	Min    int       `json:"min"`
	Max    int       `json:"max"`
	Addons []Addon   `json:"addons"`
}

// Window is a daily serving time in Kolkata ("HH:MM"); Until may be past
// midnight (earlier than From).
type Window struct {
	From  string `json:"from"`
	Until string `json:"until"`
}

func windowOf(from, until pgtype.Time) *Window {
	if !from.Valid || !until.Valid {
		return nil
	}
	return &Window{From: hm(from), Until: hm(until)}
}

// Contains reports whether t falls in the window.
func (w *Window) Contains(t time.Time) bool {
	if w == nil {
		return true
	}
	from, err1 := parseHM(w.From)
	until, err2 := parseHM(w.Until)
	if err1 != nil || err2 != nil {
		return false
	}
	lt := t.In(Kolkata)
	m := lt.Hour()*60 + lt.Minute()
	if from <= until {
		return m >= from && m < until
	}
	return m >= from || m < until // runs past midnight
}

func (w *Window) times() (pgtype.Time, pgtype.Time) {
	if w == nil {
		return pgtype.Time{}, pgtype.Time{}
	}
	return pgTime(w.From), pgTime(w.Until)
}

func (w *Window) validate() error {
	if w == nil {
		return nil
	}
	f, err1 := parseHM(w.From)
	u, err2 := parseHM(w.Until)
	if err1 != nil || err2 != nil || f == u {
		return fmt.Errorf("%w: serving times must be two different times like 07:00 and 11:30", ErrInvalid)
	}
	return nil
}

type menuExtras struct {
	variants map[uuid.UUID][]Variant
	groups   map[uuid.UUID][]AddonGroup
}

func buildExtras(vs []catalogdb.CatalogMenuVariant, gs []catalogdb.CatalogAddonGroup, as []catalogdb.CatalogAddon) menuExtras {
	x := menuExtras{variants: map[uuid.UUID][]Variant{}, groups: map[uuid.UUID][]AddonGroup{}}
	for _, v := range vs {
		x.variants[v.ItemID] = append(x.variants[v.ItemID], Variant{ID: v.ID, Name: v.Name, PricePaise: v.PricePaise})
	}
	addons := map[uuid.UUID][]Addon{}
	for _, a := range as {
		addons[a.GroupID] = append(addons[a.GroupID], Addon{ID: a.ID, Name: a.Name, PricePaise: a.PricePaise, IsVeg: a.IsVeg, IsAvailable: a.IsAvailable})
	}
	for _, g := range gs {
		list := addons[g.ID]
		if list == nil {
			list = []Addon{}
		}
		x.groups[g.ItemID] = append(x.groups[g.ItemID], AddonGroup{ID: g.ID, Name: g.Name, Min: int(g.MinSelect), Max: int(g.MaxSelect), Addons: list})
	}
	return x
}

// Choice is what a customer picked for one cart line.
type Choice struct {
	ItemID    uuid.UUID   `json:"item_id"`
	VariantID *uuid.UUID  `json:"variant_id,omitempty"`
	AddonIDs  []uuid.UUID `json:"addon_ids,omitempty"`
}

// Line problems the order service turns into messages.
const (
	ProblemUnavailable = "unavailable" // missing, out of stock or not served now
	ProblemOptions     = "options"     // size or add-ons don't fit the dish (any more)
)

// PricedLine is one cart line priced by the catalog.
type PricedLine struct {
	ItemID         uuid.UUID   `json:"item_id"`
	Name           string      `json:"name"`
	Options        string      `json:"options"` // "Full · Extra cheese"
	UnitPricePaise int64       `json:"unit_price_paise"`
	IsVeg          bool        `json:"is_veg"`
	VariantID      *uuid.UUID  `json:"variant_id,omitempty"`
	AddonIDs       []uuid.UUID `json:"addon_ids"`
	Problem        string      `json:"problem,omitempty"`
}

type pricingItem struct {
	ID          uuid.UUID
	Name        string
	PricePaise  int64
	IsVeg       bool
	IsAvailable bool
	Window      *Window
	CatWindow   *Window
	Variants    []Variant
	Groups      []AddonGroup
}

// priceChoice prices one line. Unit price = size price (or the dish price)
// plus the add-ons. Rules: a dish with sizes needs exactly one; add-ons must
// belong to the dish, be in stock and respect each group's min and max.
func priceChoice(it *pricingItem, c Choice, now time.Time) PricedLine {
	out := PricedLine{ItemID: c.ItemID, AddonIDs: []uuid.UUID{}}
	if it == nil {
		out.Problem = ProblemUnavailable
		return out
	}
	out.Name, out.IsVeg, out.UnitPricePaise = it.Name, it.IsVeg, it.PricePaise
	if !it.IsAvailable || !it.Window.Contains(now) || !it.CatWindow.Contains(now) {
		out.Problem = ProblemUnavailable
		return out
	}
	var opts []string
	switch {
	case len(it.Variants) > 0:
		if c.VariantID == nil {
			out.Problem = ProblemOptions
			return out
		}
		found := false
		for _, v := range it.Variants {
			if v.ID == *c.VariantID {
				found, out.UnitPricePaise = true, v.PricePaise
				opts = append(opts, v.Name)
				id := v.ID
				out.VariantID = &id
			}
		}
		if !found {
			out.Problem = ProblemOptions
			return out
		}
	case c.VariantID != nil:
		out.Problem = ProblemOptions
		return out
	}

	picked := map[uuid.UUID]bool{}
	for _, id := range c.AddonIDs {
		if picked[id] {
			out.Problem = ProblemOptions
			return out
		}
		picked[id] = true
	}
	used := 0
	for _, g := range it.Groups {
		n := 0
		for _, a := range g.Addons {
			if !picked[a.ID] {
				continue
			}
			if !a.IsAvailable {
				out.Problem = ProblemOptions
				return out
			}
			n++
			used++
			out.UnitPricePaise += a.PricePaise
			out.IsVeg = out.IsVeg && a.IsVeg
			opts = append(opts, a.Name)
			out.AddonIDs = append(out.AddonIDs, a.ID)
		}
		if n < g.Min || n > g.Max {
			out.Problem = ProblemOptions
			return out
		}
	}
	if used != len(picked) { // an add-on from another dish
		out.Problem = ProblemOptions
		return out
	}
	sort.Slice(out.AddonIDs, func(i, j int) bool { return out.AddonIDs[i].String() < out.AddonIDs[j].String() })
	out.Options = strings.Join(opts, " · ")
	return out
}

// Times is the window as database times (both invalid for "always").
func (w *Window) Times() (pgtype.Time, pgtype.Time) { return w.times() }
