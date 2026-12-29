package catalog

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/kaushik199501/food-delivery-app/backend/internal/catalog/catalogdb"
	"github.com/kaushik199501/food-delivery-app/backend/internal/platform/httpx"
)

// POS integration (#48): a restaurant's till sends its menu and stock. Orders
// owns the partner API and its keys; it calls these internal endpoints.

// PosMenu is a whole menu as a till sees it.
type PosMenu struct {
	RestaurantID      uuid.UUID     `json:"restaurant_id"`
	Name              string        `json:"name"`
	IsAcceptingOrders bool          `json:"is_accepting_orders"`
	Categories        []PosCategory `json:"categories"`
}

// PosCategory is a menu section with its dishes.
type PosCategory struct {
	Name  string    `json:"name"`
	Items []PosItem `json:"items"`
}

// PosItem is one dish. Code is the till's own; nil when it isn't linked.
type PosItem struct {
	ItemID      uuid.UUID    `json:"item_id"`
	Code        *string      `json:"code"`
	Name        string       `json:"name"`
	Description string       `json:"description"`
	PricePaise  int64        `json:"price_paise"`
	IsVeg       bool         `json:"is_veg"`
	IsAvailable bool         `json:"is_available"`
	Variants    []Variant    `json:"variants"`
	AddonGroups []AddonGroup `json:"addon_groups"`
}

// PosMenuInput replaces the till's part of a menu.
type PosMenuInput struct {
	Categories []struct {
		Name  string         `json:"name"`
		Items []PosItemInput `json:"items"`
	} `json:"categories"`
}

// PosItemInput is one dish from the till. What it leaves out stays as it is
// in our menu: description, sizes, add-ons, and always photos and food marks.
type PosItemInput struct {
	Code        string  `json:"code"`
	Name        string  `json:"name"`
	Description *string `json:"description"`
	PricePaise  int64   `json:"price_paise"`
	IsVeg       bool    `json:"is_veg"`
	IsAvailable *bool   `json:"is_available"` // default true
	Variants    []struct {
		Name       string `json:"name"`
		PricePaise int64  `json:"price_paise"`
	} `json:"variants"`
	AddonGroups []struct {
		Name   string `json:"name"`
		Min    int    `json:"min"`
		Max    int    `json:"max"`
		Addons []struct {
			Name        string `json:"name"`
			PricePaise  int64  `json:"price_paise"`
			IsVeg       bool   `json:"is_veg"`
			IsAvailable *bool  `json:"is_available"`
		} `json:"addons"`
	} `json:"addon_groups"`
}

// PosSyncResult says what a sync did.
type PosSyncResult struct {
	Created   int `json:"created"`
	Updated   int `json:"updated"`
	Unchanged int `json:"unchanged"`
	Hidden    int `json:"hidden"` // dishes the till no longer sends, now off sale
}

const maxPosItems = 1000

// PosMenu reads the current menu with the till's codes.
func (m *MenuEditor) PosMenu(ctx context.Context, rid uuid.UUID) (PosMenu, error) {
	r, err := m.q.GetRestaurant(ctx, rid)
	if errors.Is(err, pgx.ErrNoRows) {
		return PosMenu{}, ErrNotFound
	}
	if err != nil {
		return PosMenu{}, err
	}
	cats, codes, err := posRead(ctx, m.q, rid)
	if err != nil {
		return PosMenu{}, err
	}
	out := PosMenu{RestaurantID: rid, Name: r.Name, IsAcceptingOrders: r.IsAcceptingOrders, Categories: []PosCategory{}}
	for _, c := range cats {
		pc := PosCategory{Name: c.Name, Items: []PosItem{}}
		for _, i := range c.Items {
			p := PosItem{ItemID: i.ID, Name: i.Name, Description: i.Description, PricePaise: i.PricePaise, IsVeg: i.IsVeg, IsAvailable: i.IsAvailable, Variants: i.Variants, AddonGroups: i.AddonGroups}
			if code, ok := codes[i.ID]; ok {
				p.Code = &code
			}
			pc.Items = append(pc.Items, p)
		}
		out.Categories = append(out.Categories, pc)
	}
	return out, nil
}

// posRead loads the menu in five queries, whatever its size.
func posRead(ctx context.Context, q *catalogdb.Queries, rid uuid.UUID) ([]MenuCategory, map[uuid.UUID]string, error) {
	cats, err := q.ListMenuCategories(ctx, rid)
	if err != nil {
		return nil, nil, err
	}
	items, err := q.ListMenuItems(ctx, rid)
	if err != nil {
		return nil, nil, err
	}
	vs, err := q.ListVariantsForRestaurant(ctx, rid)
	if err != nil {
		return nil, nil, err
	}
	gs, err := q.ListAddonGroupsForRestaurant(ctx, rid)
	if err != nil {
		return nil, nil, err
	}
	as, err := q.ListAddonsForRestaurant(ctx, rid)
	if err != nil {
		return nil, nil, err
	}
	rows, err := q.ListPosCodes(ctx, rid)
	if err != nil {
		return nil, nil, err
	}
	codes := make(map[uuid.UUID]string, len(rows))
	for _, r := range rows {
		codes[r.ID] = r.PosCode
	}
	return groupMenu(cats, items, buildExtras(vs, gs, as)), codes, nil
}

func (i MenuItem) input(category uuid.UUID) ItemInput {
	in := ItemInput{
		CategoryID: category, Name: i.Name, Description: i.Description, PricePaise: i.PricePaise, IsVeg: i.IsVeg, ContainsEgg: i.ContainsEgg,
		SpiceLevel: i.SpiceLevel, Allergens: i.Allergens, Calories: i.Calories, ProteinG: i.ProteinG, DietTags: i.DietTags, Serves: i.Serves,
	}
	for _, v := range i.Variants {
		in.Variants = append(in.Variants, VariantInput{ID: &v.ID, Name: v.Name, PricePaise: v.PricePaise})
	}
	for _, g := range i.AddonGroups {
		gi := AddonGroupInput{ID: &g.ID, Name: g.Name, Min: g.Min, Max: g.Max}
		for _, a := range g.Addons {
			gi.Addons = append(gi.Addons, AddonInput{ID: &a.ID, Name: a.Name, PricePaise: a.PricePaise, IsVeg: a.IsVeg, IsAvailable: a.IsAvailable})
		}
		in.AddonGroups = append(in.AddonGroups, gi)
	}
	return in
}

// over writes the till's fields over the dish. Sizes and add-ons keep their
// id when the name is the same, so carts that hold them still work.
func (p PosItemInput) over(in ItemInput) ItemInput {
	in.Name, in.PricePaise, in.IsVeg = p.Name, p.PricePaise, p.IsVeg
	if p.Description != nil {
		in.Description = *p.Description
	}
	if p.Variants != nil {
		ids := map[string]*uuid.UUID{}
		for _, v := range in.Variants {
			ids[strings.ToLower(v.Name)] = v.ID
		}
		in.Variants = nil
		for _, v := range p.Variants {
			in.Variants = append(in.Variants, VariantInput{ID: ids[key(v.Name)], Name: v.Name, PricePaise: v.PricePaise})
		}
	}
	if p.AddonGroups != nil {
		old := map[string]AddonGroupInput{}
		for _, g := range in.AddonGroups {
			old[strings.ToLower(g.Name)] = g
		}
		in.AddonGroups = nil
		for _, g := range p.AddonGroups {
			was := old[key(g.Name)]
			delete(old, key(g.Name)) // a second group of that name is a new one
			ids := map[string]*uuid.UUID{}
			for _, a := range was.Addons {
				ids[strings.ToLower(a.Name)] = a.ID
			}
			gi := AddonGroupInput{ID: was.ID, Name: g.Name, Min: g.Min, Max: g.Max}
			for _, a := range g.Addons {
				gi.Addons = append(gi.Addons, AddonInput{ID: ids[key(a.Name)], Name: a.Name, PricePaise: a.PricePaise, IsVeg: a.IsVeg, IsAvailable: a.IsAvailable == nil || *a.IsAvailable})
			}
			in.AddonGroups = append(in.AddonGroups, gi)
		}
	}
	return in
}

// key is how names are matched: spaces and capitals don't matter.
func key(name string) string { return strings.ToLower(strings.Join(strings.Fields(name), " ")) }

// PosSync makes our menu follow the till's. A dish is found by its code, or
// the first time by its name. All of it is saved, or nothing.
func (m *MenuEditor) PosSync(ctx context.Context, rid uuid.UUID, in PosMenuInput) (PosSyncResult, error) {
	var out PosSyncResult
	total, seen := 0, map[string]bool{}
	bad := FieldErrors{}
	for i, c := range in.Categories {
		total += len(c.Items)
		if k := key(c.Name); k == "" || seen["category "+k] {
			bad[fmt.Sprintf("categories.%d.name", i)] = "duplicate"
		} else {
			seen["category "+k] = true
		}
		for j, it := range c.Items {
			at := fmt.Sprintf("categories.%d.items.%d.code", i, j)
			if !textLen(it.Code, 1, 64) {
				bad[at] = "length"
			} else if seen["item "+it.Code] {
				bad[at] = "duplicate"
			}
			seen["item "+it.Code] = true
		}
	}
	switch {
	case total == 0: // an empty menu is a mistake far more often than a wish
		return out, FieldErrors{"categories": "required"}
	case total > maxPosItems:
		return out, FieldErrors{"categories": "too_many"}
	case len(bad) > 0:
		return out, bad
	}
	err := pgx.BeginFunc(ctx, m.db, func(tx pgx.Tx) error {
		out = PosSyncResult{}
		q := m.q.WithTx(tx)
		if err := q.LockMenu(ctx, rid.String()); err != nil {
			return err
		}
		menu, codes, err := posRead(ctx, q, rid)
		if err != nil {
			return err
		}
		section := map[string]uuid.UUID{}
		for _, c := range menu { // empty ones too
			section[key(c.Name)] = c.ID
		}
		type dish struct {
			MenuItem
			category uuid.UUID
			order    int32
		}
		byCode, byName := map[string]dish{}, map[string]dish{}
		for _, c := range menu {
			for n, it := range c.Items {
				d := dish{it, c.ID, int32(n)}
				if code, ok := codes[it.ID]; ok {
					byCode[code] = d
				} else if _, twice := byName[key(it.Name)]; !twice {
					byName[key(it.Name)] = d
				}
			}
		}
		var keep []uuid.UUID
		for i, c := range in.Categories {
			cid, ok := section[key(c.Name)]
			if !ok {
				ci := CategoryInput{Name: c.Name}
				if e := ci.clean(); len(e) > 0 {
					return FieldErrors{fmt.Sprintf("categories.%d.name", i): "length"}
				}
				if len(section) >= maxCategories {
					return FieldErrors{"categories": "too_many"}
				}
				if cid, err = q.CreateCategory(ctx, catalogdb.CreateCategoryParams{RestaurantID: rid, Name: ci.Name}); err != nil {
					return err
				}
				section[key(c.Name)] = cid
			}
			for j, it := range c.Items {
				was, found := byCode[it.Code]
				if !found {
					was, found = byName[key(it.Name)]
					delete(byName, key(it.Name))
				}
				next := it.over(was.input(cid))
				if e := next.clean(); len(e) > 0 {
					return e.under(fmt.Sprintf("categories.%d.items.%d.", i, j))
				}
				available := it.IsAvailable == nil || *it.IsAvailable
				id := was.ID
				switch {
				case !found:
					from, until := next.Serves.times()
					if id, err = q.CreateItem(ctx, catalogdb.CreateItemParams{
						RestaurantID: rid, CategoryID: cid, Name: next.Name, Description: next.Description, PricePaise: next.PricePaise, IsVeg: next.IsVeg,
						Allergens: next.Allergens, DietTags: next.DietTags, AvailableFrom: from, AvailableUntil: until,
					}); err != nil {
						return err
					}
					if err := saveChildren(ctx, q, id, next); err != nil {
						return err
					}
					out.Created++
				default:
					now := was.input(was.category)
					now.clean()
					if !same(now, next) {
						if err := ReplaceDish(ctx, q, rid, id, next); err != nil {
							return err
						}
						out.Updated++
					} else if codes[id] == it.Code && was.IsAvailable == available && was.order == int32(j) {
						out.Unchanged++
						keep = append(keep, id)
						continue
					} else {
						out.Updated++
					}
				}
				keep = append(keep, id)
				if err := q.SetPosItem(ctx, catalogdb.SetPosItemParams{ID: id, RestaurantID: rid, PosCode: it.Code, IsAvailable: available, SortOrder: int32(j)}); err != nil {
					return err
				}
			}
		}
		n, err := q.HidePosItems(ctx, catalogdb.HidePosItemsParams{RestaurantID: rid, Keep: keep})
		out.Hidden = int(n)
		return err
	})
	if err != nil {
		return PosSyncResult{}, err
	}
	return out, m.catalog.InvalidateRestaurant(ctx, rid)
}

func (f FieldErrors) under(prefix string) FieldErrors {
	out := FieldErrors{}
	for k, v := range f {
		out[prefix+k] = v
	}
	return out
}

func same(a, b ItemInput) bool {
	x, _ := json.Marshal(a)
	y, _ := json.Marshal(b)
	return string(x) == string(y)
}

// PosStock marks dishes sold out or back, by the till's code, and returns the
// codes we don't know.
func (m *MenuEditor) PosStock(ctx context.Context, rid uuid.UUID, stock map[string]bool) ([]string, error) {
	p := catalogdb.SetPosStockParams{RestaurantID: rid}
	for code, on := range stock {
		p.Codes, p.Available = append(p.Codes, code), append(p.Available, on)
	}
	known, err := m.q.SetPosStock(ctx, p)
	if err != nil {
		return nil, err
	}
	for _, c := range known {
		delete(stock, c)
	}
	unknown := []string{}
	for c := range stock {
		unknown = append(unknown, c)
	}
	return unknown, m.catalog.InvalidateRestaurant(ctx, rid)
}

// PosInternalRoutes mounts what orders calls for a till (guarded by the caller).
func (h *MenuHandler) PosInternalRoutes(r chi.Router) {
	handle := func(f func(r *http.Request, id uuid.UUID, body []byte) (any, error)) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			id, err := uuid.Parse(chi.URLParam(r, "id"))
			if err != nil {
				httpx.Fail(w, http.StatusBadRequest, "invalid_request", "id must be a UUID")
				return
			}
			var body json.RawMessage
			if r.Method != http.MethodGet {
				if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 2<<20)).Decode(&body); err != nil {
					httpx.Fail(w, http.StatusBadRequest, "invalid_request", "body must be valid JSON, up to 2 MB")
					return
				}
			}
			out, err := f(r, id, body)
			h.reply(w, http.StatusOK, out, err)
		}
	}
	read := func(body []byte, dst any) error {
		if err := json.Unmarshal(body, dst); err != nil {
			return invalidf("body doesn't fit: %s", err)
		}
		return nil
	}
	r.Get("/internal/v1/pos/{id}/menu", handle(func(r *http.Request, id uuid.UUID, _ []byte) (any, error) { return h.m.PosMenu(r.Context(), id) }))
	r.Put("/internal/v1/pos/{id}/menu", handle(func(r *http.Request, id uuid.UUID, body []byte) (any, error) {
		var in PosMenuInput
		if err := read(body, &in); err != nil {
			return nil, err
		}
		return h.m.PosSync(r.Context(), id, in)
	}))
	r.Post("/internal/v1/pos/{id}/stock", handle(func(r *http.Request, id uuid.UUID, body []byte) (any, error) {
		var in struct {
			Items []struct {
				Code        string `json:"code"`
				IsAvailable *bool  `json:"is_available"`
			} `json:"items"`
		}
		if err := read(body, &in); err != nil {
			return nil, err
		}
		if len(in.Items) == 0 || len(in.Items) > maxPosItems {
			return nil, FieldErrors{"items": "required"}
		}
		stock := map[string]bool{}
		for i, it := range in.Items {
			if it.Code == "" || it.IsAvailable == nil {
				return nil, FieldErrors{fmt.Sprintf("items.%d", i): "required"}
			}
			stock[it.Code] = *it.IsAvailable
		}
		unknown, err := h.m.PosStock(r.Context(), id, stock)
		return map[string]any{"unknown": unknown}, err
	}))
	r.Post("/internal/v1/pos/{id}/store", handle(func(r *http.Request, id uuid.UUID, body []byte) (any, error) {
		var in struct {
			IsAcceptingOrders *bool `json:"is_accepting_orders"`
		}
		if err := read(body, &in); err != nil {
			return nil, err
		}
		if in.IsAcceptingOrders == nil {
			return nil, FieldErrors{"is_accepting_orders": "required"}
		}
		return in, h.m.catalog.SetAccepting(r.Context(), id, *in.IsAcceptingOrders)
	}))
}
