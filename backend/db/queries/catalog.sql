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
  AND (sqlc.narg('zone_id')::uuid IS NULL
       OR EXISTS (SELECT 1 FROM catalog.zones z WHERE z.id = sqlc.narg('zone_id')::uuid AND ST_Covers(z.area, r.location)))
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

-- name: CountZones :one
SELECT count(*) FROM catalog.zones;

-- name: ZoneAt :one
-- The smallest zone covering a point. Uses zones_area_gist.
SELECT id, name, is_paused, pause_reason
FROM catalog.zones
WHERE ST_Covers(area, ST_MakePoint(@lng::float8, @lat::float8)::geography)
ORDER BY ST_Area(area)
LIMIT 1;

-- name: RestaurantInZone :one
SELECT EXISTS (
    SELECT 1 FROM catalog.zones z JOIN catalog.restaurants r ON r.id = @restaurant_id
    WHERE z.id = @zone_id AND ST_Covers(z.area, r.location)
);

-- name: ListZones :many
SELECT id, name, is_paused, pause_reason, ST_AsGeoJSON(area)::text AS geojson, updated_at
FROM catalog.zones ORDER BY name;

-- name: CreateZone :one
INSERT INTO catalog.zones (name, area)
VALUES (@name, ST_GeomFromGeoJSON(@geojson::text)::geography)
RETURNING id;

-- name: UpdateZone :execrows
UPDATE catalog.zones SET name = @name, area = ST_GeomFromGeoJSON(@geojson::text)::geography, updated_at = now()
WHERE id = @id;

-- name: PauseZone :execrows
UPDATE catalog.zones SET is_paused = @is_paused, pause_reason = @pause_reason, updated_at = now()
WHERE id = @id;

-- name: DeleteZone :execrows
DELETE FROM catalog.zones WHERE id = $1;

-- name: ListHours :many
SELECT restaurant_id, day_of_week, opens, closes
FROM catalog.restaurant_hours
WHERE restaurant_id = ANY (@ids::uuid[])
ORDER BY restaurant_id, day_of_week, opens;

-- name: ReplaceHours :exec
-- One statement, so a restaurant is never left half-updated: drop slots that
-- are gone, then insert or update the rest.
WITH new AS (
    SELECT unnest(@days::smallint[]) AS d, unnest(@opens::time[]) AS o, unnest(@closes::time[]) AS c
), gone AS (
    DELETE FROM catalog.restaurant_hours h
    WHERE h.restaurant_id = @restaurant_id::uuid
      AND (h.day_of_week, h.opens) NOT IN (SELECT new.d, new.o FROM new)
)
INSERT INTO catalog.restaurant_hours (restaurant_id, day_of_week, opens, closes)
SELECT @restaurant_id::uuid, new.d, new.o, new.c FROM new
ON CONFLICT (restaurant_id, day_of_week, opens) DO UPDATE SET closes = EXCLUDED.closes;

-- name: ValidShape :one
SELECT ST_IsValid(ST_GeomFromGeoJSON(@geojson::text))::boolean AS ok;

-- name: GetRestaurantIDBySlug :one
SELECT id FROM catalog.restaurants WHERE slug = $1;
