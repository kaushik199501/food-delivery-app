package identity

// Saved delivery addresses (#16) and the address quality check.

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"unicode"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/kaushik199501/food-delivery-app/backend/internal/identity/identitydb"
	"github.com/kaushik199501/food-delivery-app/backend/internal/platform/geo"
)

const maxAddresses = 20

var (
	errAddressNotFound = newErr(http.StatusNotFound, "not_found", "address not found")
	errTooManyAddrs    = newErr(http.StatusConflict, "too_many_addresses", "you can save up to 20 addresses; delete one first")
)

// Address is a saved delivery address.
type Address struct {
	ID        uuid.UUID `json:"id"`
	Label     string    `json:"label"`
	LabelNote string    `json:"label_note"`
	House     string    `json:"house"`
	Area      string    `json:"area"`
	Landmark  string    `json:"landmark"`
	Lat       float64   `json:"lat"`
	Lng       float64   `json:"lng"`
	IsDefault bool      `json:"is_default"`
	// Text is the one line a rider reads: house, area, landmark.
	Text string `json:"text"`
}

// AddressInput is what the app sends to save or check an address.
type AddressInput struct {
	Label       string  `json:"label"`
	LabelNote   string  `json:"label_note"`
	House       string  `json:"house"`
	Area        string  `json:"area"`
	Landmark    string  `json:"landmark"`
	Lat         float64 `json:"lat"`
	Lng         float64 `json:"lng"`
	MakeDefault bool    `json:"make_default"`
}

// AddressWarning is a gentle "are you sure?"; the customer can save anyway.
type AddressWarning struct {
	Code    string `json:"code"`
	Message string `json:"message"`
}

// AddressCheck is the quality check result, with what the map knows about the pin.
type AddressCheck struct {
	Warnings []AddressWarning `json:"warnings"`
	Place    *geo.Place       `json:"place,omitempty"`
}

func (in *AddressInput) clean() error {
	in.Label = strings.TrimSpace(in.Label)
	in.LabelNote = strings.TrimSpace(in.LabelNote)
	in.House = strings.TrimSpace(in.House)
	in.Area = strings.TrimSpace(in.Area)
	in.Landmark = strings.TrimSpace(in.Landmark)
	switch {
	case in.Label != "home" && in.Label != "work" && in.Label != "other":
		return invalid("label must be home, work or other")
	case len([]rune(in.LabelNote)) > 30:
		return invalid("the name for this address can be up to 30 characters")
	case in.House == "":
		return invalid("add your flat or house number")
	case len([]rune(in.House)) > 100:
		return invalid("flat or house can be up to 100 characters")
	case len([]rune(in.Area)) < 3 || len([]rune(in.Area)) > 200:
		return invalid("add the building, street or area")
	case len([]rune(in.Landmark)) > 100:
		return invalid("landmark can be up to 100 characters")
	case !geo.Valid(in.Lat, in.Lng):
		return invalid("place the pin on the map")
	}
	return nil
}

// addressWarnings is the quality check: things riders get wrong at the door.
func addressWarnings(in AddressInput, place geo.Place, known bool) []AddressWarning {
	out := []AddressWarning{}
	if !strings.ContainsFunc(in.House, unicode.IsDigit) {
		out = append(out, AddressWarning{"no_flat_number", "No flat or house number. Add one so the rider finds your door."})
	}
	if known {
		names := place.Names()
		typed := squash(in.House + " " + in.Area + " " + in.Landmark)
		match := len(names) == 0
		for _, n := range names {
			if strings.Contains(typed, squash(n)) {
				match = true
				break
			}
		}
		if !match {
			out = append(out, AddressWarning{"pin_far_from_area",
				"The pin is in " + place.Area + ", which isn't in the address you typed. Check the pin or the address."})
		}
	}
	return out
}

// Common short forms, so "Park St." matches "Park Street".
var shortForms = map[string]string{"street": "st", "road": "rd", "lane": "ln", "avenue": "ave", "sarani": "sarani", "sector": "sec"}

// squash lowercases, shortens common words and drops spaces and punctuation.
func squash(s string) string {
	var b strings.Builder
	for _, w := range strings.FieldsFunc(strings.ToLower(s), func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) }) {
		if short, ok := shortForms[w]; ok {
			w = short
		}
		b.WriteString(w)
	}
	return b.String()
}

// SetPlaces turns on map lookups for the address check (Mappls in production).
func (s *Service) SetPlaces(p geo.Places) { s.places = p }

// ReversePlace tells the app what area a pin is in, to prefill the form.
func (s *Service) ReversePlace(ctx context.Context, lat, lng float64) (*geo.Place, error) {
	if !geo.Valid(lat, lng) {
		return nil, invalid("lat and lng must be a real point")
	}
	if s.places == nil {
		return nil, nil
	}
	p, ok, err := s.places.Reverse(ctx, lat, lng)
	if err != nil {
		s.log.Warn("identity: reverse geocode failed", "err", err)
		return nil, nil // the form still works without it
	}
	if !ok {
		return nil, nil
	}
	return &p, nil
}

// CheckAddress runs the quality check without saving.
func (s *Service) CheckAddress(ctx context.Context, in AddressInput) (*AddressCheck, error) {
	if err := in.clean(); err != nil {
		return nil, err
	}
	place, _ := s.ReversePlace(ctx, in.Lat, in.Lng)
	res := &AddressCheck{Place: place}
	if place != nil {
		res.Warnings = addressWarnings(in, *place, true)
	} else {
		res.Warnings = addressWarnings(in, geo.Place{}, false)
	}
	return res, nil
}

func (s *Service) Addresses(ctx context.Context, userID uuid.UUID) ([]Address, error) {
	rows, err := s.q.ListAddresses(ctx, userID)
	if err != nil {
		return nil, err
	}
	out := make([]Address, len(rows))
	for i, r := range rows {
		out[i] = toAddress(r)
	}
	return out, nil
}

func (s *Service) CreateAddress(ctx context.Context, userID uuid.UUID, in AddressInput) (*Address, error) {
	if err := in.clean(); err != nil {
		return nil, err
	}
	var out Address
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		q := s.q.WithTx(tx)
		// Serialise a user's address writes so the count and default stay right.
		if _, err := tx.Exec(ctx, `SELECT 1 FROM identity.users WHERE id = $1 FOR UPDATE`, userID); err != nil {
			return err
		}
		n, err := q.CountAddresses(ctx, userID)
		if err != nil {
			return err
		}
		if n >= maxAddresses {
			return errTooManyAddrs
		}
		def := in.MakeDefault || n == 0
		if def {
			if err := q.ClearDefaultAddress(ctx, userID); err != nil {
				return err
			}
		}
		r, err := q.CreateAddress(ctx, identitydb.CreateAddressParams{
			UserID: userID, Label: in.Label, LabelNote: in.LabelNote, House: in.House, Area: in.Area,
			Landmark: in.Landmark, Lat: in.Lat, Lng: in.Lng, IsDefault: def,
		})
		out = toAddress(r)
		return err
	})
	if err != nil {
		return nil, err
	}
	return &out, nil
}

func (s *Service) UpdateAddress(ctx context.Context, userID, id uuid.UUID, in AddressInput) (*Address, error) {
	if err := in.clean(); err != nil {
		return nil, err
	}
	var out Address
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		q := s.q.WithTx(tx)
		r, err := q.UpdateAddress(ctx, identitydb.UpdateAddressParams{
			ID: id, UserID: userID, Label: in.Label, LabelNote: in.LabelNote, House: in.House, Area: in.Area,
			Landmark: in.Landmark, Lat: in.Lat, Lng: in.Lng,
		})
		if errors.Is(err, pgx.ErrNoRows) {
			return errAddressNotFound
		} else if err != nil {
			return err
		}
		if in.MakeDefault && !r.IsDefault {
			if err := q.ClearDefaultAddress(ctx, userID); err != nil {
				return err
			}
			if _, err := q.SetDefaultAddress(ctx, identitydb.SetDefaultAddressParams{ID: id, UserID: userID}); err != nil {
				return err
			}
			r.IsDefault = true
		}
		out = toAddress(r)
		return nil
	})
	if err != nil {
		return nil, err
	}
	return &out, nil
}

func (s *Service) SetDefaultAddress(ctx context.Context, userID, id uuid.UUID) error {
	return pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		q := s.q.WithTx(tx)
		if err := q.ClearDefaultAddress(ctx, userID); err != nil {
			return err
		}
		n, err := q.SetDefaultAddress(ctx, identitydb.SetDefaultAddressParams{ID: id, UserID: userID})
		if err != nil {
			return err
		}
		if n == 0 {
			return errAddressNotFound // rolls back the clear
		}
		return nil
	})
}

func (s *Service) DeleteAddress(ctx context.Context, userID, id uuid.UUID) error {
	return pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		q := s.q.WithTx(tx)
		wasDefault, err := q.DeleteAddress(ctx, identitydb.DeleteAddressParams{ID: id, UserID: userID})
		if errors.Is(err, pgx.ErrNoRows) {
			return errAddressNotFound
		} else if err != nil {
			return err
		}
		if wasDefault {
			return q.PromoteNewestAddress(ctx, userID)
		}
		return nil
	})
}

func toAddress(r identitydb.IdentityAddress) Address {
	parts := []string{r.House, r.Area}
	if r.Landmark != "" {
		parts = append(parts, "near "+r.Landmark)
	}
	return Address{
		ID: r.ID, Label: r.Label, LabelNote: r.LabelNote, House: r.House, Area: r.Area, Landmark: r.Landmark,
		Lat: r.Lat, Lng: r.Lng, IsDefault: r.IsDefault, Text: strings.Join(parts, ", "),
	}
}
