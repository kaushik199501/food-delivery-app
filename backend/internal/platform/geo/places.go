package geo

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/redis/go-redis/v9"
)

// Place is what a map provider knows about a point: the names a person
// would write in an address there.
type Place struct {
	Area        string `json:"area"` // short, ready to show: "Park Street, Kolkata 700016"
	SubLocality string `json:"sub_locality,omitempty"`
	Locality    string `json:"locality,omitempty"`
	City        string `json:"city,omitempty"`
	Pincode     string `json:"pincode,omitempty"`
}

// Names lists the place names an address typed at this point should mention.
func (p Place) Names() []string {
	var out []string
	for _, n := range []string{p.SubLocality, p.Locality, p.Pincode} {
		if n = strings.TrimSpace(n); n != "" {
			out = append(out, n)
		}
	}
	return out
}

// Places turns a pin into a place. ok is false when the provider knows nothing there.
type Places interface {
	Reverse(ctx context.Context, lat, lng float64) (p Place, ok bool, err error)
}

// Mappls reverse-geocodes with Mappls (MapmyIndia). Key is the static REST key
// from the Mappls console.
type Mappls struct {
	Key    string
	Client *http.Client
	Base   string // tests; default https://search.mappls.com
}

func (m Mappls) Reverse(ctx context.Context, lat, lng float64) (Place, bool, error) {
	base := m.Base
	if base == "" {
		base = "https://search.mappls.com"
	}
	c := m.Client
	if c == nil {
		c = &http.Client{Timeout: 3 * time.Second}
	}
	q := url.Values{"lat": {fmt.Sprintf("%.6f", lat)}, "lng": {fmt.Sprintf("%.6f", lng)}, "access_token": {m.Key}}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, base+"/search/address/rev-geocode?"+q.Encode(), nil)
	if err != nil {
		return Place{}, false, err
	}
	res, err := c.Do(req)
	if err != nil {
		return Place{}, false, err
	}
	defer res.Body.Close()
	if res.StatusCode == http.StatusNoContent || res.StatusCode == http.StatusNotFound {
		return Place{}, false, nil
	}
	if res.StatusCode != http.StatusOK {
		return Place{}, false, fmt.Errorf("mappls rev-geocode: HTTP %d", res.StatusCode)
	}
	var body struct {
		Results []struct {
			SubSubLocality string `json:"subSubLocality"`
			SubLocality    string `json:"subLocality"`
			Locality       string `json:"locality"`
			Village        string `json:"village"`
			City           string `json:"city"`
			Pincode        string `json:"pincode"`
		} `json:"results"`
	}
	if err := json.NewDecoder(res.Body).Decode(&body); err != nil {
		return Place{}, false, fmt.Errorf("mappls rev-geocode: %w", err)
	}
	if len(body.Results) == 0 {
		return Place{}, false, nil
	}
	r := body.Results[0]
	p := Place{SubLocality: firstOf(r.SubLocality, r.SubSubLocality), Locality: firstOf(r.Locality, r.Village), City: r.City, Pincode: r.Pincode}
	p.Area = joinNonEmpty(", ", p.SubLocality, p.Locality, strings.TrimSpace(p.City+" "+p.Pincode))
	return p, p.Area != "", nil
}

// CachedPlaces keeps answers for 30 days per ~11 m square: places don't move.
type CachedPlaces struct {
	Next  Places
	Redis *redis.Client
	TTL   time.Duration
}

func (c CachedPlaces) Reverse(ctx context.Context, lat, lng float64) (Place, bool, error) {
	key := fmt.Sprintf("geo:rev:%.4f,%.4f", lat, lng)
	if b, err := c.Redis.Get(ctx, key).Bytes(); err == nil {
		var p Place
		if json.Unmarshal(b, &p) == nil {
			return p, p.Area != "", nil
		}
	}
	p, ok, err := c.Next.Reverse(ctx, lat, lng)
	if err != nil {
		return p, ok, err
	}
	ttl := c.TTL
	if ttl == 0 {
		ttl = 30 * 24 * time.Hour
	}
	if b, err := json.Marshal(p); err == nil {
		c.Redis.Set(ctx, key, b, ttl) // best effort
	}
	return p, ok, nil
}

func firstOf(vs ...string) string {
	for _, v := range vs {
		if v = strings.TrimSpace(v); v != "" {
			return v
		}
	}
	return ""
}

func joinNonEmpty(sep string, vs ...string) string {
	var out []string
	for _, v := range vs {
		if v = strings.TrimSpace(v); v != "" {
			out = append(out, v)
		}
	}
	return strings.Join(out, sep)
}
