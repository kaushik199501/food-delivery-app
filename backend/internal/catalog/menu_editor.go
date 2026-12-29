package catalog

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/kaushik199501/food-delivery-app/backend/internal/catalog/catalogdb"
	"github.com/kaushik199501/food-delivery-app/backend/internal/platform/blob"
)

// MenuEditor lets restaurant owners (and admins) build their menu: categories,
// dishes with sizes and add-ons, photos. Every change drops the cached
// restaurant page so customers see it at once.
type MenuEditor struct {
	db      DB
	q       *catalogdb.Queries
	catalog *Service
	media   blob.Store
	baseURL string // public address of media keys, e.g. a CloudFront domain
	log     *slog.Logger
}

// NewMenuEditor wires the editor. media must be publicly readable at baseURL.
func NewMenuEditor(db DB, catalog *Service, media blob.Store, baseURL string, log *slog.Logger) *MenuEditor {
	return &MenuEditor{db: db, q: catalogdb.New(db), catalog: catalog, media: media, baseURL: strings.TrimRight(baseURL, "/"), log: log}
}

const (
	maxDishPaise  = 50_000_00 // ₹50,000
	maxVariants   = 8
	maxGroups     = 6
	maxAddons     = 30
	maxCategories = 50
)

// CategoryInput is a menu section.
type CategoryInput struct {
	Name   string  `json:"name"`
	Serves *Window `json:"serves"`
}

// VariantInput is a size; ID keeps an existing one.
type VariantInput struct {
	ID         *uuid.UUID `json:"id"`
	Name       string     `json:"name"`
	PricePaise int64      `json:"price_paise"`
}

// AddonInput is an extra; ID keeps an existing one.
type AddonInput struct {
	ID          *uuid.UUID `json:"id"`
	Name        string     `json:"name"`
	PricePaise  int64      `json:"price_paise"`
	IsVeg       bool       `json:"is_veg"`
	IsAvailable bool       `json:"is_available"`
}

// AddonGroupInput is a set of extras; ID keeps an existing one.
type AddonGroupInput struct {
	ID     *uuid.UUID   `json:"id"`
	Name   string       `json:"name"`
	Min    int          `json:"min"`
	Max    int          `json:"max"`
	Addons []AddonInput `json:"addons"`
}

// ItemInput is a whole dish as the editor sends it.
type ItemInput struct {
	CategoryID  uuid.UUID `json:"category_id"`
	Name        string    `json:"name"`
	Description string    `json:"description"`
	PricePaise  int64     `json:"price_paise"`
	IsVeg       bool      `json:"is_veg"`
	ContainsEgg bool      `json:"contains_egg"`
	SpiceLevel  int       `json:"spice_level"`
	Allergens   []string  `json:"allergens"`
	// Per serving (with sizes: the smallest); nil = not stated.
	Calories    *int              `json:"calories"`
	ProteinG    *int              `json:"protein_g"`
	DietTags    []string          `json:"diet_tags"`
	Serves      *Window           `json:"serves"`
	Variants    []VariantInput    `json:"variants"`
	AddonGroups []AddonGroupInput `json:"addon_groups"`
}

func trimmed(s string, min, max int) (string, bool) {
	s = strings.Join(strings.Fields(s), " ")
	return s, textLen(s, min, max)
}

func (in *CategoryInput) clean() FieldErrors {
	bad := FieldErrors{}
	var ok bool
	if in.Name, ok = trimmed(in.Name, 2, 60); !ok {
		bad["name"] = "length"
	}
	if in.Serves.validate() != nil {
		bad["serves"] = "format"
	}
	return bad
}

// clean normalises a dish and lists what's wrong, by field. Problems inside
// sizes and add-ons are reported as variants.N / addon_groups.N(.addons.M).
func (in *ItemInput) clean() FieldErrors {
	bad := FieldErrors{}
	var ok bool
	if in.Name, ok = trimmed(in.Name, 2, 80); !ok {
		bad["name"] = "length"
	}
	in.Description = strings.TrimSpace(in.Description)
	if !textLen(in.Description, 0, 300) {
		bad["description"] = "length"
	}
	if in.SpiceLevel < 0 || in.SpiceLevel > 3 {
		bad["spice_level"] = "range"
	}
	seenA := map[string]bool{}
	var allergens []string
	for _, a := range in.Allergens {
		if !allergenSet[a] {
			bad["allergens"] = "format"
		} else if !seenA[a] {
			seenA[a] = true
			allergens = append(allergens, a)
		}
	}
	in.Allergens = allergens
	if in.Allergens == nil {
		in.Allergens = []string{}
	}
	in.cleanDiet(bad)
	if in.Serves.validate() != nil {
		bad["serves"] = "format"
	}

	switch n := len(in.Variants); {
	case n == 1:
		bad["variants"] = "need_two" // one size is just the price
	case n > maxVariants:
		bad["variants"] = "too_many"
	case n == 0:
		if in.PricePaise <= 0 || in.PricePaise > maxDishPaise {
			bad["price_paise"] = "range"
		}
	default:
		seen := map[string]bool{}
		for i := range in.Variants {
			v := &in.Variants[i]
			k := fmt.Sprintf("variants.%d", i)
			if v.Name, ok = trimmed(v.Name, 1, 40); !ok {
				bad[k] = "length"
			} else if seen[strings.ToLower(v.Name)] {
				bad[k] = "duplicate"
			} else if v.PricePaise <= 0 || v.PricePaise > maxDishPaise {
				bad[k] = "range"
			}
			seen[strings.ToLower(v.Name)] = true
			if i == 0 || v.PricePaise < in.PricePaise {
				in.PricePaise = v.PricePaise // a dish with sizes shows "from" its cheapest
			}
		}
	}

	if len(in.AddonGroups) > maxGroups {
		bad["addon_groups"] = "too_many"
	}
	for i := range in.AddonGroups {
		g := &in.AddonGroups[i]
		k := fmt.Sprintf("addon_groups.%d", i)
		if g.Name, ok = trimmed(g.Name, 2, 60); !ok {
			bad[k] = "length"
			continue
		}
		if len(g.Addons) == 0 || len(g.Addons) > maxAddons {
			bad[k] = "addon_count"
			continue
		}
		if g.Max < 1 || g.Min < 0 || g.Min > g.Max || g.Max > len(g.Addons) {
			bad[k] = "min_max"
		}
		seen := map[string]bool{}
		for j := range g.Addons {
			a := &g.Addons[j]
			ka := fmt.Sprintf("%s.addons.%d", k, j)
			if a.Name, ok = trimmed(a.Name, 1, 60); !ok {
				bad[ka] = "length"
			} else if seen[strings.ToLower(a.Name)] {
				bad[ka] = "duplicate"
			} else if a.PricePaise < 0 || a.PricePaise > maxDishPaise {
				bad[ka] = "range"
			}
			seen[strings.ToLower(a.Name)] = true
		}
	}
	return bad
}

// CreateCategory adds a section at the end of the menu.
func (m *MenuEditor) CreateCategory(ctx context.Context, rid uuid.UUID, in CategoryInput) (uuid.UUID, error) {
	if bad := in.clean(); len(bad) > 0 {
		return uuid.Nil, bad
	}
	cats, err := m.q.ListMenuCategories(ctx, rid)
	if err != nil {
		return uuid.Nil, err
	}
	if len(cats) >= maxCategories {
		return uuid.Nil, FieldErrors{"name": "too_many"}
	}
	for _, c := range cats {
		if strings.EqualFold(c.Name, in.Name) {
			return uuid.Nil, FieldErrors{"name": "duplicate"}
		}
	}
	from, until := in.Serves.times()
	id, err := m.q.CreateCategory(ctx, catalogdb.CreateCategoryParams{RestaurantID: rid, Name: in.Name, AvailableFrom: from, AvailableUntil: until})
	if err != nil {
		return uuid.Nil, err
	}
	return id, m.catalog.InvalidateRestaurant(ctx, rid)
}

// UpdateCategory renames a section or changes its serving time.
func (m *MenuEditor) UpdateCategory(ctx context.Context, rid, cid uuid.UUID, in CategoryInput) error {
	if bad := in.clean(); len(bad) > 0 {
		return bad
	}
	from, until := in.Serves.times()
	n, err := m.q.UpdateCategory(ctx, catalogdb.UpdateCategoryParams{ID: cid, RestaurantID: rid, Name: in.Name, AvailableFrom: from, AvailableUntil: until})
	if err != nil {
		return err
	}
	if n == 0 {
		return ErrNotFound
	}
	return m.catalog.InvalidateRestaurant(ctx, rid)
}

// DeleteCategory removes an empty section.
func (m *MenuEditor) DeleteCategory(ctx context.Context, rid, cid uuid.UUID) error {
	n, err := m.q.DeleteEmptyCategory(ctx, catalogdb.DeleteEmptyCategoryParams{ID: cid, RestaurantID: rid})
	if err != nil {
		return err
	}
	if n == 0 {
		ok, err := m.q.CategoryExists(ctx, catalogdb.CategoryExistsParams{ID: cid, RestaurantID: rid})
		if err != nil {
			return err
		}
		if ok {
			return fmt.Errorf("%w: move or delete its dishes first", ErrConflict)
		}
		return ErrNotFound
	}
	return m.catalog.InvalidateRestaurant(ctx, rid)
}

// OrderCategories sets the order sections appear in.
func (m *MenuEditor) OrderCategories(ctx context.Context, rid uuid.UUID, ids []uuid.UUID) error {
	if len(ids) == 0 || len(ids) > maxCategories {
		return fmt.Errorf("%w: send the category ids in order", ErrInvalid)
	}
	if _, err := m.q.OrderCategories(ctx, catalogdb.OrderCategoriesParams{RestaurantID: rid, Ids: ids}); err != nil {
		return err
	}
	return m.catalog.InvalidateRestaurant(ctx, rid)
}

// OrderItems sets the order of dishes in one section.
func (m *MenuEditor) OrderItems(ctx context.Context, rid, cid uuid.UUID, ids []uuid.UUID) error {
	if len(ids) == 0 || len(ids) > 500 {
		return fmt.Errorf("%w: send the dish ids in order", ErrInvalid)
	}
	if _, err := m.q.OrderItems(ctx, catalogdb.OrderItemsParams{RestaurantID: rid, CategoryID: cid, Ids: ids}); err != nil {
		return err
	}
	return m.catalog.InvalidateRestaurant(ctx, rid)
}

// SaveItem creates a dish (itemID nil) or replaces one, with its sizes and
// add-ons, in one transaction. Sizes and add-ons sent with their id keep it.
func (m *MenuEditor) SaveItem(ctx context.Context, rid uuid.UUID, itemID *uuid.UUID, in ItemInput) (uuid.UUID, error) {
	if bad := in.clean(); len(bad) > 0 {
		return uuid.Nil, bad
	}
	var id uuid.UUID
	err := pgx.BeginFunc(ctx, m.db, func(tx pgx.Tx) error {
		q := m.q.WithTx(tx)
		ok, err := q.CategoryExists(ctx, catalogdb.CategoryExistsParams{ID: in.CategoryID, RestaurantID: rid})
		if err != nil {
			return err
		}
		if !ok {
			return FieldErrors{"category_id": "required"}
		}
		from, until := in.Serves.times()
		if itemID == nil {
			id, err = q.CreateItem(ctx, catalogdb.CreateItemParams{
				RestaurantID: rid, CategoryID: in.CategoryID, Name: in.Name, Description: in.Description,
				PricePaise: in.PricePaise, IsVeg: in.IsVeg, ContainsEgg: in.ContainsEgg, SpiceLevel: int16(in.SpiceLevel),
				Allergens: in.Allergens, Calories: int4(in.Calories), ProteinG: int2(in.ProteinG), DietTags: in.DietTags, AvailableFrom: from, AvailableUntil: until,
			})
			if err != nil {
				return err
			}
			return saveChildren(ctx, q, id, in)
		}
		id = *itemID
		return ReplaceDish(ctx, q, rid, id, in)
	})
	if err != nil {
		return uuid.Nil, err
	}
	return id, m.catalog.InvalidateRestaurant(ctx, rid)
}

// ReplaceDish checks a dish and writes it over an existing one, with its sizes
// and add-ons, using q (call it inside a transaction). The seed uses it; the
// caller must drop the restaurant's cached page.
func ReplaceDish(ctx context.Context, q *catalogdb.Queries, rid, itemID uuid.UUID, in ItemInput) error {
	if bad := in.clean(); len(bad) > 0 {
		return bad
	}
	from, until := in.Serves.times()
	n, err := q.UpdateItem(ctx, catalogdb.UpdateItemParams{
		ID: itemID, RestaurantID: rid, CategoryID: in.CategoryID, Name: in.Name, Description: in.Description,
		PricePaise: in.PricePaise, IsVeg: in.IsVeg, ContainsEgg: in.ContainsEgg, SpiceLevel: int16(in.SpiceLevel),
		Allergens: in.Allergens, Calories: int4(in.Calories), ProteinG: int2(in.ProteinG), DietTags: in.DietTags, AvailableFrom: from, AvailableUntil: until,
	})
	if err != nil {
		return err
	}
	if n == 0 {
		return ErrNotFound
	}
	return saveChildren(ctx, q, itemID, in)
}

var errForeignChild = fmt.Errorf("%w: a size or add-on belongs to another dish", ErrInvalid)

func idOrNew(p *uuid.UUID) uuid.UUID {
	if p != nil {
		return *p
	}
	return uuid.New()
}

func saveChildren(ctx context.Context, q *catalogdb.Queries, itemID uuid.UUID, in ItemInput) error {
	keep := make([]uuid.UUID, len(in.Variants))
	for i, v := range in.Variants {
		keep[i] = idOrNew(v.ID)
		in.Variants[i].ID = &keep[i]
	}
	if err := q.DeleteVariantsExcept(ctx, catalogdb.DeleteVariantsExceptParams{ItemID: itemID, Keep: keep}); err != nil {
		return err
	}
	for i, v := range in.Variants {
		n, err := q.UpsertVariant(ctx, catalogdb.UpsertVariantParams{ID: *v.ID, ItemID: itemID, Name: v.Name, PricePaise: v.PricePaise, SortOrder: int32(i)})
		if err != nil {
			return err
		}
		if n == 0 {
			return errForeignChild
		}
	}

	keepG := make([]uuid.UUID, len(in.AddonGroups))
	for i, g := range in.AddonGroups {
		keepG[i] = idOrNew(g.ID)
		in.AddonGroups[i].ID = &keepG[i]
	}
	if err := q.DeleteAddonGroupsExcept(ctx, catalogdb.DeleteAddonGroupsExceptParams{ItemID: itemID, Keep: keepG}); err != nil {
		return err
	}
	for i, g := range in.AddonGroups {
		n, err := q.UpsertAddonGroup(ctx, catalogdb.UpsertAddonGroupParams{
			ID: *g.ID, ItemID: itemID, Name: g.Name, MinSelect: int32(g.Min), MaxSelect: int32(g.Max), SortOrder: int32(i),
		})
		if err != nil {
			return err
		}
		if n == 0 {
			return errForeignChild
		}
		keepA := make([]uuid.UUID, len(g.Addons))
		for j, a := range g.Addons {
			keepA[j] = idOrNew(a.ID)
		}
		if err := q.DeleteAddonsExcept(ctx, catalogdb.DeleteAddonsExceptParams{GroupID: *g.ID, Keep: keepA}); err != nil {
			return err
		}
		for j, a := range g.Addons {
			n, err := q.UpsertAddon(ctx, catalogdb.UpsertAddonParams{
				ID: keepA[j], GroupID: *g.ID, Name: a.Name, PricePaise: a.PricePaise, IsVeg: a.IsVeg, IsAvailable: a.IsAvailable, SortOrder: int32(j),
			})
			if err != nil {
				return err
			}
			if n == 0 {
				return errForeignChild
			}
		}
	}
	return nil
}

// DeleteItem removes a dish and its photo. Past orders keep their own copy
// of the name and price.
func (m *MenuEditor) DeleteItem(ctx context.Context, rid, itemID uuid.UUID) error {
	url, err := m.q.DeleteItem(ctx, catalogdb.DeleteItemParams{ID: itemID, RestaurantID: rid})
	if errors.Is(err, pgx.ErrNoRows) {
		return ErrNotFound
	}
	if err != nil {
		return err
	}
	m.dropPhoto(ctx, url)
	return m.catalog.InvalidateRestaurant(ctx, rid)
}

// SetPhoto shrinks and stores a dish photo and returns its public address.
func (m *MenuEditor) SetPhoto(ctx context.Context, rid, itemID uuid.UUID, data []byte) (string, error) {
	old, err := m.q.GetItemImage(ctx, catalogdb.GetItemImageParams{ID: itemID, RestaurantID: rid})
	if errors.Is(err, pgx.ErrNoRows) {
		return "", ErrNotFound
	}
	if err != nil {
		return "", err
	}
	small, err := shrinkPhoto(data)
	if errors.Is(err, errBadPhoto) {
		return "", FieldErrors{"photo": "type"}
	}
	if err != nil {
		return "", err
	}
	// A new name every time, so browsers and the CDN can cache forever.
	key := fmt.Sprintf("menu/%s/%s-%s.jpg", rid, itemID, uuid.NewString()[:8])
	if err := m.media.Put(ctx, key, "image/jpeg", small); err != nil {
		return "", err
	}
	url := m.baseURL + "/" + key
	n, err := m.q.SetItemImage(ctx, catalogdb.SetItemImageParams{ID: itemID, RestaurantID: rid, ImageUrl: url})
	if err != nil || n == 0 {
		_ = m.media.Delete(ctx, key)
		if err == nil {
			err = ErrNotFound
		}
		return "", err
	}
	m.dropPhoto(ctx, old)
	return url, m.catalog.InvalidateRestaurant(ctx, rid)
}

// RemovePhoto takes a dish's photo off.
func (m *MenuEditor) RemovePhoto(ctx context.Context, rid, itemID uuid.UUID) error {
	old, err := m.q.GetItemImage(ctx, catalogdb.GetItemImageParams{ID: itemID, RestaurantID: rid})
	if errors.Is(err, pgx.ErrNoRows) {
		return ErrNotFound
	}
	if err != nil {
		return err
	}
	if _, err := m.q.SetItemImage(ctx, catalogdb.SetItemImageParams{ID: itemID, RestaurantID: rid, ImageUrl: ""}); err != nil {
		return err
	}
	m.dropPhoto(ctx, old)
	return m.catalog.InvalidateRestaurant(ctx, rid)
}

// dropPhoto deletes a photo we stored; outside links (seed data) are left.
func (m *MenuEditor) dropPhoto(ctx context.Context, url string) {
	key, ok := strings.CutPrefix(url, m.baseURL+"/")
	if !ok || url == "" {
		return
	}
	if err := m.media.Delete(ctx, key); err != nil {
		m.log.Warn("menu: old photo not deleted", "key", key, "err", err)
	}
}

func int4(n *int) pgtype.Int4 {
	if n == nil {
		return pgtype.Int4{}
	}
	return pgtype.Int4{Int32: int32(*n), Valid: true}
}

func int2(n *int) pgtype.Int2 {
	if n == nil {
		return pgtype.Int2{}
	}
	return pgtype.Int2{Int16: int16(*n), Valid: true}
}
