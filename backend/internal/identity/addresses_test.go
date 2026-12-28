package identity

import (
	"testing"

	"github.com/kaushik199501/food-delivery-app/backend/internal/platform/geo"
)

func TestAddressWarnings(t *testing.T) {
	parkStreet := geo.Place{Area: "Park Street, Kolkata 700016", SubLocality: "Park Street", Locality: "Mullick Bazar", Pincode: "700016"}
	cases := []struct {
		name  string
		in    AddressInput
		place geo.Place
		known bool
		want  []string
	}{
		{"good", AddressInput{House: "Flat 4B, 2nd floor", Area: "Kanak Apartments, Park St."}, parkStreet, true, nil},
		{"pincode is enough", AddressInput{House: "12", Area: "Sunrise Tower, 700016"}, parkStreet, true, nil},
		{"no flat number", AddressInput{House: "Ground floor", Area: "Park Street"}, parkStreet, true, []string{"no_flat_number"}},
		{"pin elsewhere", AddressInput{House: "7A", Area: "Salt Lake Sector V"}, parkStreet, true, []string{"pin_far_from_area"}},
		{"map unknown", AddressInput{House: "7A", Area: "Salt Lake Sector V"}, geo.Place{}, false, nil},
		{"both", AddressInput{House: "top floor", Area: "Gariahat"}, parkStreet, true, []string{"no_flat_number", "pin_far_from_area"}},
	}
	for _, c := range cases {
		got := addressWarnings(c.in, c.place, c.known)
		if len(got) != len(c.want) {
			t.Errorf("%s: got %v, want %v", c.name, got, c.want)
			continue
		}
		for i := range got {
			if got[i].Code != c.want[i] {
				t.Errorf("%s: got %v, want %v", c.name, got, c.want)
			}
		}
	}
}

func TestAddressInputClean(t *testing.T) {
	ok := AddressInput{Label: "home", House: " 4B ", Area: "Park Street", Lat: 22.55, Lng: 88.35}
	if err := ok.clean(); err != nil || ok.House != "4B" {
		t.Fatalf("%v %q", err, ok.House)
	}
	for name, in := range map[string]AddressInput{
		"label":  {Label: "office", House: "1", Area: "Park Street", Lat: 22.55, Lng: 88.35},
		"house":  {Label: "home", House: "  ", Area: "Park Street", Lat: 22.55, Lng: 88.35},
		"area":   {Label: "home", House: "1", Area: "x", Lat: 22.55, Lng: 88.35},
		"no pin": {Label: "home", House: "1", Area: "Park Street"},
	} {
		if err := in.clean(); err == nil {
			t.Errorf("%s: want an error", name)
		}
	}
}
