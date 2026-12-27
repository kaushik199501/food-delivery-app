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

	"github.com/kaushik199501/food-delivery-app/backend/internal/catalog/catalogdb"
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

	return pgx.BeginFunc(ctx, pool, func(tx pgx.Tx) error {
		n, err := Seed(ctx, catalogdb.New(tx))
		if err == nil {
			fmt.Printf("seeded %d restaurants\n", n)
		}
		return err
	})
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
	}
	if err := seedServiceability(ctx, q); err != nil {
		return 0, err
	}
	return len(restaurants), nil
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
