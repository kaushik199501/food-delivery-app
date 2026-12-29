// Command seed loads fake Kolkata restaurants and menus. It is idempotent:
// running it again refreshes the same restaurants (matched by slug).
package main

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/kaushik199501/food-delivery-app/backend/internal/catalog"
	"github.com/kaushik199501/food-delivery-app/backend/internal/catalog/catalogdb"
	"github.com/kaushik199501/food-delivery-app/backend/internal/orders/ordersdb"
	"github.com/kaushik199501/food-delivery-app/backend/internal/platform/cache"
	"github.com/kaushik199501/food-delivery-app/backend/internal/platform/config"
	"github.com/kaushik199501/food-delivery-app/backend/internal/platform/db"
)

func main() {
	if err := run(context.Background()); err != nil {
		fmt.Fprintln(os.Stderr, "seed:", err)
		os.Exit(1)
	}
}

func run(ctx context.Context) error {
	url, err := config.MustEnv("DATABASE_URL")
	if err != nil {
		return err
	}
	pool, err := db.Open(ctx, url)
	if err != nil {
		return err
	}
	defer pool.Close()

	err = pgx.BeginFunc(ctx, pool, func(tx pgx.Tx) error {
		n, err := Seed(ctx, catalogdb.New(tx))
		if err != nil {
			return err
		}
		var thakurbari uuid.UUID
		if err := tx.QueryRow(ctx, `SELECT id FROM catalog.restaurants WHERE slug = 'park-street-thakurbari'`).Scan(&thakurbari); err != nil {
			return err
		}
		if err := SeedCoupons(ctx, ordersdb.New(tx), thakurbari); err != nil {
			return err
		}
		if err := SeedMemberPlans(ctx, ordersdb.New(tx)); err != nil {
			return err
		}
		fmt.Printf("seeded %d restaurants\n", n)
		return nil
	})
	if err != nil {
		return err
	}
	return clearPages(ctx, pool)
}

// clearPages drops the cached restaurant pages: the seed rewrites menus with
// new dish ids, and a cached page would offer dishes that no longer exist.
func clearPages(ctx context.Context, pool interface {
	Query(context.Context, string, ...any) (pgx.Rows, error)
}) error {
	url := os.Getenv("REDIS_URL")
	if url == "" {
		return nil
	}
	c, err := cache.NewRedis(ctx, url)
	if err != nil {
		return fmt.Errorf("clear cached pages: %w", err)
	}
	defer c.Client.Close()
	slugs := make([]string, len(restaurants))
	for i, r := range restaurants {
		slugs[i] = r.Slug
	}
	rows, err := pool.Query(ctx, `SELECT id FROM catalog.restaurants WHERE slug = ANY($1)`, slugs)
	if err != nil {
		return err
	}
	ids, err := pgx.CollectRows(rows, pgx.RowTo[uuid.UUID])
	if err != nil {
		return err
	}
	keys := make([]string, len(ids))
	for i, id := range ids {
		keys[i] = catalog.PageKey(id)
	}
	return c.Delete(ctx, keys...)
}

// Seed writes every seed restaurant and its menu using q.
func Seed(ctx context.Context, q *catalogdb.Queries) (int, error) {
	for _, r := range restaurants {
		id, err := q.UpsertRestaurant(ctx, catalogdb.UpsertRestaurantParams{
			Slug: r.Slug, Name: r.Name, Description: r.Desc, Cuisines: r.Cuisines,
			Address: r.Address + ", Kolkata", Area: r.Area, Lat: r.Lat, Lng: r.Lng,
			AvgCostForTwoPaise: r.CostForTwoRupees * 100, Rating: r.Rating, RatingCount: r.RatingCount,
			PrepTimeMinutes: r.PrepMinutes, IsPureVeg: r.PureVeg,
		})
		if err != nil {
			return 0, fmt.Errorf("%s: %w", r.Slug, err)
		}
		if err := q.DeleteMenuForRestaurant(ctx, id); err != nil {
			return 0, err
		}
		var items []catalogdb.InsertMenuItemsParams
		for ci, c := range r.Menu {
			if r.PureVeg && !allVeg(c.Items) {
				return 0, fmt.Errorf("%s: pure-veg restaurant has non-veg items in %q", r.Slug, c.Name)
			}
			catID, err := q.InsertMenuCategory(ctx, catalogdb.InsertMenuCategoryParams{
				RestaurantID: id, Name: c.Name, SortOrder: int32(ci),
			})
			if err != nil {
				return 0, err
			}
			for ii, it := range c.Items {
				items = append(items, catalogdb.InsertMenuItemsParams{
					RestaurantID: id, CategoryID: catID, Name: it.Name, Description: it.Desc,
					PricePaise: it.Rupees * 100, IsVeg: it.Veg, SortOrder: int32(ii),
				})
			}
		}
		// One COPY per restaurant instead of one INSERT per item.
		if _, err := q.InsertMenuItems(ctx, items); err != nil {
			return 0, fmt.Errorf("%s items: %w", r.Slug, err)
		}
		if err := seedMenuDepth(ctx, q, id, r.Slug); err != nil {
			return 0, fmt.Errorf("%s extras: %w", r.Slug, err)
		}
	}
	if err := seedServiceability(ctx, q); err != nil {
		return 0, err
	}
	if err := seedBanners(ctx, q); err != nil {
		return 0, err
	}
	return len(restaurants), nil
}

// seedMenuDepth adds the sizes, add-ons, marks and serving times from
// seedExtras and seedServes, through the same checks the menu editor uses.
func seedMenuDepth(ctx context.Context, q *catalogdb.Queries, rid uuid.UUID, slug string) error {
	if serves := seedServes[slug]; len(serves) > 0 {
		cats, err := q.ListMenuCategories(ctx, rid)
		if err != nil {
			return err
		}
		for _, c := range cats {
			if w, ok := serves[c.Name]; ok {
				from, until := (&catalog.Window{From: w[0], Until: w[1]}).Times()
				if _, err := q.UpdateCategory(ctx, catalogdb.UpdateCategoryParams{ID: c.ID, RestaurantID: rid, Name: c.Name, AvailableFrom: from, AvailableUntil: until}); err != nil {
					return err
				}
			}
		}
	}
	extras := seedExtras[slug]
	items, err := q.ListMenuItems(ctx, rid)
	if err != nil {
		return err
	}
	for _, it := range items {
		x, ok := extras[it.Name]
		health, healthy := seedHealths[it.Name]
		if !ok && !healthy {
			continue
		}
		in := catalog.ItemInput{
			CategoryID: it.CategoryID, Name: it.Name, Description: it.Description, PricePaise: it.PricePaise,
			IsVeg: it.IsVeg, ContainsEgg: x.Egg, SpiceLevel: x.Spice, Allergens: x.Allergens,
		}
		if healthy {
			in.Calories, in.ProteinG, in.DietTags = &health.Calories, &health.Protein, health.Tags
		}
		for _, sz := range x.Sizes {
			p := sz.Rupees * 100
			if p == 0 { // "Half" / "Full" from the dish price
				p = it.PricePaise
				if sz.Name == "Half" {
					p = (it.PricePaise*6/10 + 999) / 1000 * 1000
				}
			}
			in.Variants = append(in.Variants, catalog.VariantInput{Name: sz.Name, PricePaise: p})
		}
		for _, g := range x.Groups {
			gi := catalog.AddonGroupInput{Name: g.Name, Min: g.Min, Max: g.Max}
			for _, a := range g.Addons {
				gi.Addons = append(gi.Addons, catalog.AddonInput{Name: a.Name, PricePaise: a.Rupees * 100, IsVeg: a.Veg, IsAvailable: true})
			}
			in.AddonGroups = append(in.AddonGroups, gi)
		}
		if err := catalog.ReplaceDish(ctx, q, rid, it.ID, in); err != nil {
			return fmt.Errorf("%s: %w", it.Name, err)
		}
	}
	return nil
}

// seedBanners adds two home banners, only when there are none, so an admin's
// own banners are never touched.
func seedBanners(ctx context.Context, q *catalogdb.Queries) error {
	have, err := q.ListBanners(ctx)
	if err != nil || len(have) > 0 {
		return err
	}
	for _, b := range []catalogdb.CreateBannerParams{
		{Title: "Hungry? Fast picks", Subtitle: "Hot food at your door in 30 minutes", TargetKind: "collection", Target: "fast", IsActive: true},
		{Title: "Biryani o'clock", Subtitle: "Kolkata biryani with the aloo, from the best handis", TargetKind: "cuisine", Target: "biryani", IsActive: true},
	} {
		if _, err := q.CreateBanner(ctx, b); err != nil {
			return fmt.Errorf("banner %q: %w", b.Title, err)
		}
	}
	return nil
}

// SeedCoupons adds three demo coupons, only when there are none, so an
// admin's own coupons are never touched.
func SeedCoupons(ctx context.Context, q *ordersdb.Queries, thakurbari uuid.UUID) error {
	have, err := q.ListCoupons(ctx)
	if err != nil || len(have) > 0 {
		return err
	}
	for _, c := range []ordersdb.CreateCouponParams{
		{Code: "WELCOME", Title: "Free delivery on your first order", Description: "For new customers, any restaurant",
			Kind: "free_delivery", FundedBy: "platform", FirstOrderOnly: true},
		{Code: "FEAST100", Title: "₹100 off on ₹499 and above", Description: "Any restaurant, twice per customer",
			Kind: "flat", Value: 10000, MinOrderPaise: 49900, FundedBy: "platform", PerUserLimit: 2},
		{Code: "THAKUR20", Title: "20% off up to ₹120", Description: "Thakurbari Kitchen's own offer on ₹299 and above",
			Kind: "percent", Value: 2000, MaxDiscountPaise: 12000, MinOrderPaise: 29900, FundedBy: "restaurant",
			RestaurantID: uuid.NullUUID{UUID: thakurbari, Valid: true}, PerUserLimit: 3},
	} {
		c.IsPublic, c.IsActive = true, true
		if c.PerUserLimit == 0 {
			c.PerUserLimit = 1
		}
		if _, err := q.CreateCoupon(ctx, c); err != nil {
			return fmt.Errorf("coupon %s: %w", c.Code, err)
		}
	}
	return nil
}

// SeedMemberPlans adds two demo membership plans (#40), only when there are none.
func SeedMemberPlans(ctx context.Context, q *ordersdb.Queries) error {
	have, err := q.ListMemberPlans(ctx)
	if err != nil || len(have) > 0 {
		return err
	}
	for _, p := range []ordersdb.CreateMemberPlanParams{
		{Name: "Plus monthly", PricePaise: 14900, Days: 30, RefundDays: 7},
		{Name: "Plus 3 months", PricePaise: 34900, Days: 90, RefundDays: 7},
	} {
		p.FreeDelivery, p.FreeDeliveryMinPaise = true, 19900
		p.DiscountBps, p.DiscountMaxPaise, p.DiscountMinPaise, p.IsActive = 1000, 7500, 29900, true
		if _, err := q.CreateMemberPlan(ctx, p); err != nil {
			return fmt.Errorf("plan %s: %w", p.Name, err)
		}
	}
	return nil
}

// seedServiceability adds the launch zone and opening hours, without touching
// zones or hours someone has already set.
func seedServiceability(ctx context.Context, q *catalogdb.Queries) error {
	n, err := q.CountZones(ctx)
	if err != nil {
		return err
	}
	if n == 0 {
		ring := append(append([][2]float64(nil), launchZone...), launchZone[0])
		gj, _ := json.Marshal(map[string]any{"type": "Polygon", "coordinates": [][][2]float64{ring}})
		if _, err := q.CreateZone(ctx, catalogdb.CreateZoneParams{Name: "Kolkata launch area", Geojson: string(gj)}); err != nil {
			return fmt.Errorf("launch zone: %w", err)
		}
	}
	for _, r := range restaurants {
		slots, ok := seedHours[r.Slug]
		if !ok {
			continue
		}
		id, err := q.GetRestaurantIDBySlug(ctx, r.Slug)
		if err != nil {
			return err
		}
		if have, err := q.ListHours(ctx, []uuid.UUID{id}); err != nil {
			return err
		} else if len(have) > 0 {
			continue
		}
		p := catalogdb.ReplaceHoursParams{RestaurantID: id}
		for day := int16(0); day < 7; day++ {
			for _, sl := range slots {
				o, c, _ := strings.Cut(sl, "-")
				p.Days = append(p.Days, day)
				p.Opens = append(p.Opens, hhmm(o))
				p.Closes = append(p.Closes, hhmm(c))
			}
		}
		if err := q.ReplaceHours(ctx, p); err != nil {
			return fmt.Errorf("%s hours: %w", r.Slug, err)
		}
	}
	return nil
}

func hhmm(s string) pgtype.Time {
	t, err := time.Parse("15:04", s)
	if err != nil {
		panic("seed: bad time " + s)
	}
	return pgtype.Time{Microseconds: int64(t.Hour()*60+t.Minute()) * 60e6, Valid: true}
}

func allVeg(items []seedItem) bool {
	for _, it := range items {
		if !it.Veg {
			return false
		}
	}
	return true
}
