// Command seed loads fake Kolkata restaurants and menus. It is idempotent:
// running it again refreshes the same restaurants (matched by slug).
package main

import (
	"context"
	"fmt"
	"os"

	"github.com/jackc/pgx/v5"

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
	return len(restaurants), nil
}

func allVeg(items []seedItem) bool {
	for _, it := range items {
		if !it.Veg {
			return false
		}
	}
	return true
}
