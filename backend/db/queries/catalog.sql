-- name: ListNearbyRestaurants :many
-- Open restaurants within radius, nearest first. Uses restaurants_location_gist.
SELECT
    r.id, r.slug, r.name, r.cuisines, r.area,
    r.avg_cost_for_two_paise, r.rating, r.rating_count, r.prep_time_minutes,
    r.is_pure_veg, r.is_accepting_orders, r.image_url,
    ST_Y(r.location::geometry)::float8 AS lat,
    ST_X(r.location::geometry)::float8 AS lng,
    ST_Distance(r.location, ST_MakePoint(@lng::float8, @lat::float8)::geography)::float8 AS distance_m
FROM catalog.restaurants r
WHERE ST_DWithin(r.location, ST_MakePoint(@lng::float8, @lat::float8)::geography, @radius_m::float8)
  AND (sqlc.narg('query')::text IS NULL
       OR r.name % sqlc.narg('query')::text
       OR r.name ILIKE '%' || sqlc.narg('query')::text || '%'
       OR lower(sqlc.narg('query')::text) = ANY (r.cuisines))
ORDER BY r.location <-> ST_MakePoint(@lng::float8, @lat::float8)::geography
LIMIT @max_results::int;

-- name: GetRestaurant :one
SELECT
    r.id, r.slug, r.name, r.description, r.cuisines, r.address, r.area,
    r.avg_cost_for_two_paise, r.rating, r.rating_count, r.prep_time_minutes,
    r.is_pure_veg, r.is_accepting_orders, r.image_url,
    ST_Y(r.location::geometry)::float8 AS lat,
    ST_X(r.location::geometry)::float8 AS lng
FROM catalog.restaurants r
WHERE r.id = @id;

-- name: ListMenuCategories :many
SELECT id, name, sort_order
FROM catalog.menu_categories
WHERE restaurant_id = @restaurant_id
ORDER BY sort_order, name;

-- name: ListMenuItems :many
-- All items of a restaurant in one query (no per-category queries).
SELECT id, category_id, name, description, price_paise, is_veg, is_available, image_url, sort_order
FROM catalog.menu_items
WHERE restaurant_id = @restaurant_id
ORDER BY category_id, sort_order, name;

-- name: UpsertRestaurant :one
INSERT INTO catalog.restaurants (
    slug, name, description, cuisines, address, area, location,
    avg_cost_for_two_paise, rating, rating_count, prep_time_minutes, is_pure_veg, image_url
) VALUES (
    @slug, @name, @description, @cuisines, @address, @area,
    ST_MakePoint(@lng::float8, @lat::float8)::geography,
    @avg_cost_for_two_paise, @rating, @rating_count, @prep_time_minutes, @is_pure_veg, @image_url
)
ON CONFLICT (slug) DO UPDATE SET
    name = EXCLUDED.name,
    description = EXCLUDED.description,
    cuisines = EXCLUDED.cuisines,
    address = EXCLUDED.address,
    area = EXCLUDED.area,
    location = EXCLUDED.location,
    avg_cost_for_two_paise = EXCLUDED.avg_cost_for_two_paise,
    rating = EXCLUDED.rating,
    rating_count = EXCLUDED.rating_count,
    prep_time_minutes = EXCLUDED.prep_time_minutes,
    is_pure_veg = EXCLUDED.is_pure_veg,
    image_url = EXCLUDED.image_url,
    updated_at = now()
RETURNING id;

-- name: DeleteMenuForRestaurant :exec
DELETE FROM catalog.menu_categories WHERE restaurant_id = @restaurant_id;

-- name: InsertMenuCategory :one
INSERT INTO catalog.menu_categories (restaurant_id, name, sort_order)
VALUES (@restaurant_id, @name, @sort_order)
RETURNING id;

-- name: InsertMenuItems :copyfrom
INSERT INTO catalog.menu_items (
    restaurant_id, category_id, name, description, price_paise, is_veg, image_url, sort_order
) VALUES (
    @restaurant_id, @category_id, @name, @description, @price_paise, @is_veg, @image_url, @sort_order
);

-- name: ListMenuItemsByIDs :many
-- Price check for an order: only items of this restaurant, in one query.
SELECT id, name, price_paise, is_veg, is_available
FROM catalog.menu_items
WHERE restaurant_id = @restaurant_id AND id = ANY(@ids::uuid[]);

-- name: SetRestaurantAccepting :execrows
UPDATE catalog.restaurants SET is_accepting_orders = @accepting, updated_at = now() WHERE id = @id;

-- name: SetMenuItemAvailable :execrows
-- Scoped by restaurant so staff of one restaurant can't touch another's menu.
UPDATE catalog.menu_items SET is_available = @available
WHERE id = @id AND restaurant_id = @restaurant_id;

-- name: AdminListRestaurants :many
-- All restaurants by name, optionally matching q. One row more than a page.
SELECT
    r.id, r.slug, r.name, r.description, r.cuisines, r.address, r.area,
    r.avg_cost_for_two_paise, r.rating, r.rating_count, r.prep_time_minutes,
    r.is_pure_veg, r.is_accepting_orders, r.image_url,
    ST_Y(r.location::geometry)::float8 AS lat,
    ST_X(r.location::geometry)::float8 AS lng
FROM catalog.restaurants r
WHERE sqlc.narg('q')::text IS NULL OR r.name ILIKE '%' || sqlc.narg('q') || '%' OR r.area ILIKE '%' || sqlc.narg('q') || '%'
ORDER BY r.name
LIMIT @max_results OFFSET @skip;
