package catalog

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"log/slog"
	"net/http"
	"strconv"
	"sync"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"

	"github.com/kaushik199501/food-delivery-app/backend/internal/catalog/catalogdb"
	"github.com/kaushik199501/food-delivery-app/backend/internal/platform/auth"
	"github.com/kaushik199501/food-delivery-app/backend/internal/platform/cache"
	"github.com/kaushik199501/food-delivery-app/backend/internal/platform/httpx"
)

// Visits counts how many people open a restaurant's menu and put something in
// the cart, for the owner's insights (#47). The apps report each step; a
// person counts once a day per step. Who it was is only a keyed hash in the
// cache, gone by the next day; the database gets plain totals.
type Visits struct {
	q     *catalogdb.Queries
	cache cache.Cache
	key   []byte
	log   *slog.Logger
	now   func() time.Time

	mu     sync.Mutex
	counts map[visitDay]visitCount
}

type visitDay struct {
	restaurant uuid.UUID
	day        string
}

type visitCount struct{ menu, cart int64 }

// Steps a customer takes on the way to an order.
const (
	StepMenu = "menu"
	StepCart = "cart"
)

const (
	visitsFlush = 15 * time.Second
	maxPending  = 20_000 // restaurants waiting to be saved; more than this is made-up ids
)

// NewVisits counts visits into db, remembering who was counted in c.
func NewVisits(db catalogdb.DBTX, c cache.Cache, secret string, log *slog.Logger) *Visits {
	if secret == "" {
		secret = uuid.NewString()
	}
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write([]byte("catalog visits v1"))
	return &Visits{q: catalogdb.New(db), cache: c, key: mac.Sum(nil), log: log, now: time.Now, counts: map[visitDay]visitCount{}}
}

// Seen counts one step by one person, once a day.
func (v *Visits) Seen(ctx context.Context, restaurant uuid.UUID, step string, who Visitor) error {
	if step != StepMenu && step != StepCart {
		return invalidf("step must be menu or cart")
	}
	if step == StepCart { // a cart from earlier: they are on the menu too
		if err := v.Seen(ctx, restaurant, StepMenu, who); err != nil {
			return err
		}
	}
	day := dayOf(v.now()).Format(time.DateOnly)
	mac := hmac.New(sha256.New, v.key)
	mac.Write([]byte(day + " " + restaurant.String() + " " + step + " " + who.name()))
	first, err := v.cache.First(ctx, "catalog:visit:"+hex.EncodeToString(mac.Sum(nil)[:16]), 25*time.Hour)
	if err != nil || !first {
		return err
	}
	v.mu.Lock()
	defer v.mu.Unlock()
	k := visitDay{restaurant, day}
	n, known := v.counts[k]
	if !known && len(v.counts) >= maxPending {
		return nil
	}
	if step == StepMenu {
		n.menu++
	} else {
		n.cart++
	}
	v.counts[k] = n
	return nil
}

func (v *Visits) flush(ctx context.Context) error {
	v.mu.Lock()
	got := v.counts
	v.counts = map[visitDay]visitCount{}
	v.mu.Unlock()
	if len(got) == 0 {
		return nil
	}
	var p catalogdb.AddMenuVisitsParams
	for k, n := range got {
		d, _ := time.Parse(time.DateOnly, k.day)
		p.RestaurantIds, p.Days = append(p.RestaurantIds, k.restaurant), append(p.Days, pgDay(d))
		p.Menus, p.Carts = append(p.Menus, n.menu), append(p.Carts, n.cart)
	}
	err := v.q.AddMenuVisits(ctx, p)
	if err != nil { // keep them for the next try
		v.mu.Lock()
		for k, n := range got {
			c := v.counts[k]
			v.counts[k] = visitCount{c.menu + n.menu, c.cart + n.cart}
		}
		v.mu.Unlock()
	}
	return err
}

// Run saves the counts every few seconds until ctx ends, then once more.
func (v *Visits) Run(ctx context.Context) {
	t := time.NewTicker(visitsFlush)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			last, cancel := context.WithTimeout(context.WithoutCancel(ctx), 3*time.Second)
			defer cancel()
			if err := v.flush(last); err != nil {
				v.log.Warn("catalog: last menu visits not saved", "err", err)
			}
			return
		case <-t.C:
			if err := v.flush(ctx); err != nil {
				v.log.Warn("catalog: menu visits", "err", err)
			}
		}
	}
}

// MenuVisitDay is one day's people on a menu.
type MenuVisitDay struct {
	Day  string `json:"day"`
	Menu int64  `json:"menu"`
	Cart int64  `json:"cart"`
}

// Days are the last days (Kolkata) somebody visited, oldest first.
func (v *Visits) Days(ctx context.Context, restaurant uuid.UUID, days int) ([]MenuVisitDay, error) {
	if days < 1 || days > 90 {
		return nil, invalidf("days must be 1 to 90")
	}
	rows, err := v.q.ListMenuVisits(ctx, catalogdb.ListMenuVisitsParams{RestaurantID: restaurant, FromDay: pgDay(dayOf(v.now()).AddDate(0, 0, 1-days))})
	if err != nil {
		return nil, err
	}
	out := make([]MenuVisitDay, 0, len(rows))
	for _, r := range rows {
		out = append(out, MenuVisitDay{Day: r.Day.Time.Format(time.DateOnly), Menu: r.Menu, Cart: r.Cart})
	}
	return out, nil
}

// VisitRoutes mounts the report from the apps and the owner's or manager's view of it.
func (h *Handler) VisitRoutes(r chi.Router, v *Visits) {
	id := func(w http.ResponseWriter, r *http.Request) (uuid.UUID, bool) {
		id, err := uuid.Parse(chi.URLParam(r, "id"))
		if err != nil {
			httpx.Fail(w, http.StatusBadRequest, "invalid_request", "id must be a UUID")
		}
		return id, err == nil
	}
	r.With(h.verifier.Optional()).Post("/v1/restaurants/{id}/visits", func(w http.ResponseWriter, r *http.Request) {
		restaurant, ok := id(w, r)
		if !ok {
			return
		}
		var b struct {
			Step string `json:"step"`
		}
		if !decodeJSON(w, r, &b) {
			return
		}
		who := Visitor{Address: clientAddress(r), Agent: r.UserAgent()}
		if c, ok := auth.FromContext(r.Context()); ok {
			who.UserID, _ = c.UserID()
		}
		if err := v.Seen(r.Context(), restaurant, b.Step, who); err != nil {
			h.done(w, err, nil)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	})
	r.With(h.verifier.Middleware(auth.RoleRestaurantOwner, auth.RoleRestaurantManager)).Get("/v1/restaurants/{id}/visits", func(w http.ResponseWriter, r *http.Request) {
		restaurant, ok := id(w, r)
		if !ok {
			return
		}
		if c, ok := auth.FromContext(r.Context()); !ok || !c.Manages(restaurant) {
			httpx.Fail(w, http.StatusForbidden, "forbidden", "only the owner or a manager can see this")
			return
		}
		days := 30
		if s := r.URL.Query().Get("days"); s != "" {
			days, _ = strconv.Atoi(s) // not a number becomes 0, which is refused
		}
		out, err := v.Days(r.Context(), restaurant, days)
		h.done(w, err, map[string]any{"days": out})
	})
}

// VisitInternalRoutes gives orders the outlets to compare one with.
func (h *Handler) VisitInternalRoutes(r chi.Router, v *Visits) {
	r.Get("/internal/v1/restaurants/{id}/peers", func(w http.ResponseWriter, r *http.Request) {
		id, err := uuid.Parse(chi.URLParam(r, "id"))
		if err != nil {
			httpx.Fail(w, http.StatusBadRequest, "invalid_request", "id must be a UUID")
			return
		}
		rows, err := v.q.SimilarOutlets(r.Context(), id)
		if rows == nil {
			rows = []catalogdb.SimilarOutletsRow{}
		}
		h.done(w, err, map[string]any{"peers": rows})
	})
}
