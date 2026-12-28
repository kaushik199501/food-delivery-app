package catalog

import (
	"context"
	"log/slog"
	"net/http"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/kaushik199501/food-delivery-app/backend/internal/catalog/catalogdb"
	"github.com/kaushik199501/food-delivery-app/backend/internal/platform/auth"
	"github.com/kaushik199501/food-delivery-app/backend/internal/platform/flags"
	"github.com/kaushik199501/food-delivery-app/backend/internal/platform/geo"
	"github.com/kaushik199501/food-delivery-app/backend/internal/platform/httpx"
)

// Flags serves feature flags (#31). The list is read on every app start, so
// it is cached in memory for flagTTL; a change shows everywhere within that.
type Flags struct {
	q   *catalogdb.Queries
	svc *Service
	log *slog.Logger
	now func() time.Time

	mu   sync.Mutex
	list []flags.Flag
	at   time.Time
}

const flagTTL = 30 * time.Second

var flagKey = regexp.MustCompile(`^[a-z][a-z0-9_]{1,48}$`)

// NewFlags wires the flag store; svc finds the caller's zone.
func NewFlags(db catalogdb.DBTX, svc *Service, log *slog.Logger) *Flags {
	return &Flags{q: catalogdb.New(db), svc: svc, log: log, now: time.Now}
}

// AdminFlag is a flag as the admin panel lists it.
type AdminFlag struct {
	flags.Flag
	UpdatedAt time.Time `json:"updated_at"`
}

// All lists every flag, straight from the database.
func (f *Flags) All(ctx context.Context) ([]AdminFlag, error) {
	rows, err := f.q.ListFlags(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]AdminFlag, len(rows))
	for i, r := range rows {
		out[i] = AdminFlag{Flag: toFlag(r), UpdatedAt: r.UpdatedAt.Time}
	}
	return out, nil
}

func toFlag(r catalogdb.CatalogFlag) flags.Flag {
	return flags.Flag{Key: r.Key, Description: r.Description, Enabled: r.Enabled, Zones: r.Zones, Groups: r.Groups, Percent: int(r.Percent)}
}

func (f *Flags) cached(ctx context.Context) ([]flags.Flag, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.list != nil && f.now().Sub(f.at) < flagTTL {
		return f.list, nil
	}
	rows, err := f.q.ListFlags(ctx)
	if err != nil {
		return nil, err
	}
	f.list = make([]flags.Flag, len(rows))
	for i, r := range rows {
		f.list[i] = toFlag(r)
	}
	f.at = f.now()
	return f.list, nil
}

// For answers which flags are on for the caller (c is nil for guests) at an
// optional location. Every flag is listed, on or off, so apps never guess.
func (f *Flags) For(ctx context.Context, c *auth.Claims, at *geo.Point) (map[string]bool, error) {
	list, err := f.cached(ctx)
	if err != nil {
		return nil, err
	}
	var zone uuid.UUID
	if at != nil && slices.ContainsFunc(list, func(x flags.Flag) bool { return len(x.Zones) > 0 }) {
		z, err := f.svc.ZoneAt(ctx, at.Lat, at.Lng)
		if err != nil {
			return nil, err
		}
		if z.ID != nil {
			zone = *z.ID
		}
	}
	s := flags.SubjectOf(c, zone)
	out := make(map[string]bool, len(list))
	for _, x := range list {
		out[x.Key] = x.On(s)
	}
	return out, nil
}

// Save creates or changes a flag.
func (f *Flags) Save(ctx context.Context, in flags.Flag, by uuid.UUID) error {
	in.Description = strings.TrimSpace(in.Description)
	switch {
	case !flagKey.MatchString(in.Key):
		return invalidf("name must be 2-49 lower-case letters, digits or _, starting with a letter")
	case len([]rune(in.Description)) > 200:
		return invalidf("description can be up to 200 characters")
	case in.Percent < 0 || in.Percent > 100:
		return invalidf("rollout must be 0 to 100%%")
	}
	for _, g := range in.Groups {
		if !slices.Contains(flags.Groups, g) {
			return invalidf("unknown group %q", g)
		}
	}
	if len(in.Zones) > 0 {
		zs, err := f.svc.Zones(ctx)
		if err != nil {
			return err
		}
		for _, id := range in.Zones {
			if !slices.ContainsFunc(zs, func(z Zone) bool { return z.ID == id }) {
				return invalidf("zone %s doesn't exist", id)
			}
		}
	}
	if in.Zones == nil {
		in.Zones = []uuid.UUID{}
	}
	if in.Groups == nil {
		in.Groups = []string{}
	}
	err := f.q.UpsertFlag(ctx, catalogdb.UpsertFlagParams{
		Key: in.Key, Description: in.Description, Enabled: in.Enabled, Zones: in.Zones, Groups: in.Groups,
		Percent: int16(in.Percent), UpdatedBy: pgtype.UUID{Bytes: by, Valid: by != uuid.Nil},
	})
	f.forget()
	return err
}

// Delete removes a flag; apps then treat it as off.
func (f *Flags) Delete(ctx context.Context, key string) error {
	n, err := f.q.DeleteFlag(ctx, key)
	f.forget()
	if err == nil && n == 0 {
		return ErrNotFound
	}
	return err
}

func (f *Flags) forget() {
	f.mu.Lock()
	f.list = nil
	f.mu.Unlock()
}

// FlagRoutes mounts GET /v1/flags (anyone; answers per person when signed in)
// and the admin endpoints (admins only, see platform/auth/staff.go).
func (h *Handler) FlagRoutes(r chi.Router, f *Flags) {
	r.With(h.verifier.Optional()).Get("/v1/flags", func(w http.ResponseWriter, r *http.Request) {
		var at *geo.Point
		q := r.URL.Query()
		if q.Get("lat") != "" || q.Get("lng") != "" {
			lat, err1 := strconv.ParseFloat(q.Get("lat"), 64)
			lng, err2 := strconv.ParseFloat(q.Get("lng"), 64)
			if err1 != nil || err2 != nil || !geo.Valid(lat, lng) {
				httpx.Fail(w, http.StatusBadRequest, "invalid_request", "lat and lng must be a valid location")
				return
			}
			at = &geo.Point{Lat: lat, Lng: lng}
		}
		c, _ := auth.FromContext(r.Context())
		on, err := f.For(r.Context(), c, at)
		if err != nil {
			h.done(w, err, nil)
			return
		}
		// Personal answers must not be shared by caches; a short private cache is fine.
		w.Header().Set("Cache-Control", "private, max-age=60")
		httpx.JSON(w, http.StatusOK, map[string]any{"flags": on})
	})
	r.Group(func(r chi.Router) {
		r.Use(h.verifier.Staff())
		r.Get("/v1/admin/flags", func(w http.ResponseWriter, r *http.Request) {
			list, err := f.All(r.Context())
			h.done(w, err, map[string]any{"flags": list})
		})
		r.Put("/v1/admin/flags/{key}", func(w http.ResponseWriter, r *http.Request) {
			var in flags.Flag
			if !decodeJSON(w, r, &in) {
				return
			}
			in.Key = chi.URLParam(r, "key")
			c, _ := auth.FromContext(r.Context())
			by, _ := c.UserID()
			if err := f.Save(r.Context(), in, by); err != nil {
				h.done(w, err, nil)
				return
			}
			w.WriteHeader(http.StatusNoContent)
		})
		r.Delete("/v1/admin/flags/{key}", func(w http.ResponseWriter, r *http.Request) {
			if err := f.Delete(r.Context(), chi.URLParam(r, "key")); err != nil {
				h.done(w, err, nil)
				return
			}
			w.WriteHeader(http.StatusNoContent)
		})
	})
}
