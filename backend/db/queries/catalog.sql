-- name: ListNearbyRestaurants :many
-- Open restaurants within radius, nearest first. Uses restaurants_location_gist.
SELECT
    r.id, r.slug, r.name, r.cuisines, r.area,
    r.avg_cost_for_two_paise, r.rating, r.rating_count, r.prep_time_minutes,
    r.is_pure_veg, r.is_accepting_orders, r.image_url,
    CASE WHEN r.busy_until > now() THEN r.busy_extra_minutes ELSE 0 END::int AS busy_minutes,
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
    r.is_pure_veg, r.is_accepting_orders, r.offers_pickup, r.image_url,
    CASE WHEN r.busy_until > now() THEN r.busy_extra_minutes ELSE 0 END::int AS busy_minutes,
    CASE WHEN r.busy_until > now() THEN r.busy_until END::timestamptz AS busy_until,
    ST_Y(r.location::geometry)::float8 AS lat,
    ST_X(r.location::geometry)::float8 AS lng
FROM catalog.restaurants r
WHERE r.id = @id;

-- name: ListMenuCategories :many
SELECT id, name, sort_order, available_from, available_until
FROM catalog.menu_categories
WHERE restaurant_id = @restaurant_id
ORDER BY sort_order, name;

-- name: ListMenuItems :many
-- All items of a restaurant in one query (no per-category queries).
SELECT id, category_id, name, description, price_paise, is_veg, is_available, image_url, sort_order,
       contains_egg, spice_level, allergens, calories, protein_g, diet_tags, available_from, available_until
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
SELECT i.id, i.name, i.price_paise, i.is_veg, i.is_available,
       i.available_from, i.available_until,
       c.available_from AS category_from, c.available_until AS category_until
FROM catalog.menu_items i
JOIN catalog.menu_categories c ON c.id = i.category_id
WHERE i.restaurant_id = @restaurant_id AND i.id = ANY(@ids::uuid[]);

-- name: SetRestaurantAccepting :execrows
UPDATE catalog.restaurants SET is_accepting_orders = @accepting, updated_at = now() WHERE id = @id;

-- name: SetRestaurantPickup :execrows
UPDATE catalog.restaurants SET offers_pickup = @offers_pickup, updated_at = now() WHERE id = @id;

-- name: SetMenuItemAvailable :execrows
-- Scoped by restaurant so staff of one restaurant can't touch another's menu.
UPDATE catalog.menu_items SET is_available = @available
WHERE id = @id AND restaurant_id = @restaurant_id;

-- name: AdminListRestaurants :many
-- All restaurants by name, optionally matching q. One row more than a page.
SELECT
    r.id, r.slug, r.name, r.description, r.cuisines, r.address, r.area,
    r.avg_cost_for_two_paise, r.rating, r.rating_count, r.prep_time_minutes,
    r.is_pure_veg, r.is_accepting_orders, r.offers_pickup, r.image_url,
    CASE WHEN r.busy_until > now() THEN r.busy_extra_minutes ELSE 0 END::int AS busy_minutes,
    CASE WHEN r.busy_until > now() THEN r.busy_until END::timestamptz AS busy_until,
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
SELECT id, name, is_paused, pause_reason, delay_minutes, delay_reason, extra_fee_paise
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
SELECT id, name, is_paused, pause_reason, delay_minutes, delay_reason, extra_fee_paise, ST_AsGeoJSON(area)::text AS geojson, updated_at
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

-- name: SetZoneDelay :execrows
-- "On time" (0 minutes) also ends any extra fee: the zone is back to normal.
UPDATE catalog.zones SET delay_minutes = @delay_minutes, delay_reason = @delay_reason,
    extra_fee_paise = CASE WHEN @delay_minutes::smallint = 0 THEN 0 ELSE extra_fee_paise END, updated_at = now()
WHERE id = @id;

-- name: SetRestaurantBusy :execrows
UPDATE catalog.restaurants SET busy_extra_minutes = @extra_minutes, busy_until = sqlc.narg('until'), updated_at = now()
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

-- ---------- Restaurant onboarding (#18) ----------

-- name: GetApplicationByUser :one
SELECT id, user_id, status, outlet_name, contact_phone, address, area,
       (location IS NOT NULL)::boolean AS has_location,
       coalesce(ST_Y(location::geometry), 0)::float8 AS lat,
       coalesce(ST_X(location::geometry), 0)::float8 AS lng,
       cuisines, avg_cost_for_two_paise, is_pure_veg,
       fssai_number, gstin, pan, legal_name,
       bank_holder_name, bank_account_enc, bank_account_last4, bank_ifsc,
       documents, checks, contract_version, commission_bps, accepted_at,
       submitted_at, reviewed_at, decision_reason, restaurant_id, role_granted, created_at, updated_at
FROM catalog.applications WHERE user_id = @user_id
ORDER BY (status IN ('draft', 'submitted', 'changes_requested')) DESC, created_at DESC LIMIT 1;

-- name: GetApplication :one
SELECT id, user_id, status, outlet_name, contact_phone, address, area,
       (location IS NOT NULL)::boolean AS has_location,
       coalesce(ST_Y(location::geometry), 0)::float8 AS lat,
       coalesce(ST_X(location::geometry), 0)::float8 AS lng,
       cuisines, avg_cost_for_two_paise, is_pure_veg,
       fssai_number, gstin, pan, legal_name,
       bank_holder_name, bank_account_enc, bank_account_last4, bank_ifsc,
       documents, checks, contract_version, commission_bps, accepted_at,
       submitted_at, reviewed_at, decision_reason, restaurant_id, role_granted, created_at, updated_at
FROM catalog.applications WHERE id = @id;

-- name: CreateApplication :one
INSERT INTO catalog.applications (user_id) VALUES (@user_id)
ON CONFLICT (user_id) WHERE status IN ('draft', 'submitted', 'changes_requested') DO UPDATE SET user_id = EXCLUDED.user_id
RETURNING id;

-- Saves the form. Only while the applicant may still edit it.
-- name: SaveApplication :execrows
UPDATE catalog.applications SET
    outlet_name = @outlet_name, contact_phone = @contact_phone, address = @address, area = @area,
    location = CASE WHEN sqlc.narg('lat')::float8 IS NULL THEN NULL
                    ELSE ST_SetSRID(ST_MakePoint(sqlc.narg('lng')::float8, sqlc.narg('lat')::float8), 4326)::geography END,
    cuisines = @cuisines, avg_cost_for_two_paise = @avg_cost_for_two_paise, is_pure_veg = @is_pure_veg,
    fssai_number = @fssai_number, gstin = @gstin, pan = @pan, legal_name = @legal_name,
    bank_holder_name = @bank_holder_name,
    bank_account_enc = coalesce(sqlc.narg('bank_account_enc'), bank_account_enc),
    bank_account_last4 = coalesce(sqlc.narg('bank_account_last4'), bank_account_last4),
    bank_ifsc = @bank_ifsc,
    updated_at = now()
WHERE id = @id AND status IN ('draft', 'changes_requested');

-- name: SetApplicationDocuments :execrows
UPDATE catalog.applications SET documents = @documents, updated_at = now()
WHERE id = @id AND status IN ('draft', 'changes_requested');

-- name: SubmitApplication :execrows
UPDATE catalog.applications SET
    status = 'submitted', checks = @checks, contract_version = @contract_version,
    commission_bps = @commission_bps, accepted_at = now(), accepted_ip = @accepted_ip,
    submitted_at = now(), decision_reason = '', updated_at = now()
WHERE id = @id AND status IN ('draft', 'changes_requested');

-- name: ListApplications :many
SELECT id, status, outlet_name, area, legal_name, submitted_at, reviewed_at, updated_at
FROM catalog.applications
WHERE status = @status
ORDER BY submitted_at NULLS LAST, id
LIMIT @max_results OFFSET @skip;

-- name: CountApplications :many
SELECT status, count(*)::bigint AS n FROM catalog.applications GROUP BY status;

-- name: DecideApplication :execrows
UPDATE catalog.applications SET
    status = @status, reviewed_by = @reviewed_by, reviewed_at = now(), decision_reason = @reason, updated_at = now()
WHERE id = @id AND status = 'submitted';

-- name: ApproveApplication :execrows
UPDATE catalog.applications SET
    status = 'approved', restaurant_id = @restaurant_id, reviewed_by = @reviewed_by,
    reviewed_at = now(), decision_reason = '', updated_at = now()
WHERE id = @id AND status = 'submitted';

-- name: MarkRoleGranted :exec
UPDATE catalog.applications SET role_granted = true, updated_at = now() WHERE id = @id;

-- name: SlugTaken :one
SELECT EXISTS (SELECT 1 FROM catalog.restaurants WHERE slug = @slug)::boolean AS taken;

-- New restaurants start closed to orders: the owner adds a menu first.
-- name: CreateRestaurantFromApplication :one
INSERT INTO catalog.restaurants (slug, name, cuisines, address, area, location,
                                 avg_cost_for_two_paise, is_pure_veg, is_accepting_orders)
SELECT @slug::text, a.outlet_name, a.cuisines, a.address, a.area, a.location, a.avg_cost_for_two_paise, a.is_pure_veg, false
FROM catalog.applications a WHERE a.id = @application_id AND a.location IS NOT NULL
RETURNING catalog.restaurants.id;

-- ---------- Menu depth (#19) ----------
-- Sizes and add-ons for a whole restaurant (menu page) or a few items (price
-- check): three queries however many items there are.

-- name: ListVariantsForRestaurant :many
SELECT v.id, v.item_id, v.name, v.price_paise, v.sort_order
FROM catalog.menu_variants v JOIN catalog.menu_items i ON i.id = v.item_id
WHERE i.restaurant_id = @restaurant_id
ORDER BY v.item_id, v.sort_order, v.price_paise;

-- name: ListAddonGroupsForRestaurant :many
SELECT g.id, g.item_id, g.name, g.min_select, g.max_select, g.sort_order
FROM catalog.addon_groups g JOIN catalog.menu_items i ON i.id = g.item_id
WHERE i.restaurant_id = @restaurant_id
ORDER BY g.item_id, g.sort_order;

-- name: ListAddonsForRestaurant :many
SELECT a.id, a.group_id, a.name, a.price_paise, a.is_veg, a.is_available, a.sort_order
FROM catalog.addons a
JOIN catalog.addon_groups g ON g.id = a.group_id
JOIN catalog.menu_items i ON i.id = g.item_id
WHERE i.restaurant_id = @restaurant_id
ORDER BY a.group_id, a.sort_order;

-- name: ListVariantsByItems :many
SELECT id, item_id, name, price_paise, sort_order
FROM catalog.menu_variants WHERE item_id = ANY(@ids::uuid[])
ORDER BY item_id, sort_order, price_paise;

-- name: ListAddonGroupsByItems :many
SELECT id, item_id, name, min_select, max_select, sort_order
FROM catalog.addon_groups WHERE item_id = ANY(@ids::uuid[])
ORDER BY item_id, sort_order;

-- name: ListAddonsByItems :many
SELECT a.id, a.group_id, a.name, a.price_paise, a.is_veg, a.is_available, a.sort_order
FROM catalog.addons a JOIN catalog.addon_groups g ON g.id = a.group_id
WHERE g.item_id = ANY(@ids::uuid[])
ORDER BY a.group_id, a.sort_order;

-- Menu editor. Every statement is scoped by restaurant so one restaurant's
-- staff can't touch another's menu.

-- name: CreateCategory :one
INSERT INTO catalog.menu_categories (restaurant_id, name, sort_order, available_from, available_until)
VALUES (@restaurant_id, @name,
        (SELECT coalesce(max(sort_order), 0) + 1 FROM catalog.menu_categories WHERE restaurant_id = @restaurant_id),
        sqlc.narg('available_from'), sqlc.narg('available_until'))
RETURNING id;

-- name: UpdateCategory :execrows
UPDATE catalog.menu_categories
SET name = @name, available_from = sqlc.narg('available_from'), available_until = sqlc.narg('available_until')
WHERE id = @id AND restaurant_id = @restaurant_id;

-- name: DeleteEmptyCategory :execrows
DELETE FROM catalog.menu_categories c
WHERE c.id = @id AND c.restaurant_id = @restaurant_id
  AND NOT EXISTS (SELECT 1 FROM catalog.menu_items i WHERE i.category_id = c.id);

-- name: CategoryExists :one
SELECT EXISTS (SELECT 1 FROM catalog.menu_categories WHERE id = @id AND restaurant_id = @restaurant_id)::boolean AS ok;

-- name: OrderCategories :execrows
UPDATE catalog.menu_categories c SET sort_order = o.n
FROM unnest(@ids::uuid[]) WITH ORDINALITY AS o(id, n)
WHERE c.id = o.id AND c.restaurant_id = @restaurant_id;

-- name: OrderItems :execrows
UPDATE catalog.menu_items i SET sort_order = o.n
FROM unnest(@ids::uuid[]) WITH ORDINALITY AS o(id, n)
WHERE i.id = o.id AND i.restaurant_id = @restaurant_id AND i.category_id = @category_id;

-- name: CreateItem :one
INSERT INTO catalog.menu_items (restaurant_id, category_id, name, description, price_paise, is_veg,
                                contains_egg, spice_level, allergens, calories, protein_g, diet_tags,
                                available_from, available_until, sort_order)
VALUES (@restaurant_id, @category_id, @name, @description, @price_paise, @is_veg,
        @contains_egg, @spice_level, @allergens, sqlc.narg('calories'), sqlc.narg('protein_g'), @diet_tags,
        sqlc.narg('available_from'), sqlc.narg('available_until'),
        (SELECT coalesce(max(sort_order), 0) + 1 FROM catalog.menu_items WHERE category_id = @category_id))
RETURNING id;

-- name: UpdateItem :execrows
UPDATE catalog.menu_items SET
    category_id = @category_id, name = @name, description = @description, price_paise = @price_paise,
    is_veg = @is_veg, contains_egg = @contains_egg, spice_level = @spice_level, allergens = @allergens,
    calories = sqlc.narg('calories'), protein_g = sqlc.narg('protein_g'), diet_tags = @diet_tags,
    available_from = sqlc.narg('available_from'), available_until = sqlc.narg('available_until')
WHERE id = @id AND restaurant_id = @restaurant_id;

-- name: DeleteItem :one
DELETE FROM catalog.menu_items WHERE id = @id AND restaurant_id = @restaurant_id
RETURNING image_url;

-- name: GetItemImage :one
SELECT image_url FROM catalog.menu_items WHERE id = @id AND restaurant_id = @restaurant_id;

-- name: SetItemImage :execrows
UPDATE catalog.menu_items SET image_url = @image_url WHERE id = @id AND restaurant_id = @restaurant_id;

-- Children are kept by ID, so a cart holding a size or add-on still finds it
-- after the owner edits the dish. Anything not sent is removed.

-- name: DeleteVariantsExcept :exec
DELETE FROM catalog.menu_variants WHERE item_id = @item_id AND NOT (id = ANY(@keep::uuid[]));

-- name: UpsertVariant :execrows
INSERT INTO catalog.menu_variants (id, item_id, name, price_paise, sort_order)
VALUES (@id, @item_id, @name, @price_paise, @sort_order)
ON CONFLICT (id) DO UPDATE SET name = EXCLUDED.name, price_paise = EXCLUDED.price_paise, sort_order = EXCLUDED.sort_order
WHERE catalog.menu_variants.item_id = EXCLUDED.item_id;

-- name: DeleteAddonGroupsExcept :exec
DELETE FROM catalog.addon_groups WHERE item_id = @item_id AND NOT (id = ANY(@keep::uuid[]));

-- name: UpsertAddonGroup :execrows
INSERT INTO catalog.addon_groups (id, item_id, name, min_select, max_select, sort_order)
VALUES (@id, @item_id, @name, @min_select, @max_select, @sort_order)
ON CONFLICT (id) DO UPDATE SET name = EXCLUDED.name, min_select = EXCLUDED.min_select,
    max_select = EXCLUDED.max_select, sort_order = EXCLUDED.sort_order
WHERE catalog.addon_groups.item_id = EXCLUDED.item_id;

-- name: DeleteAddonsExcept :exec
DELETE FROM catalog.addons WHERE group_id = @group_id AND NOT (id = ANY(@keep::uuid[]));

-- name: UpsertAddon :execrows
INSERT INTO catalog.addons (id, group_id, name, price_paise, is_veg, is_available, sort_order)
VALUES (@id, @group_id, @name, @price_paise, @is_veg, @is_available, @sort_order)
ON CONFLICT (id) DO UPDATE SET name = EXCLUDED.name, price_paise = EXCLUDED.price_paise,
    is_veg = EXCLUDED.is_veg, is_available = EXCLUDED.is_available, sort_order = EXCLUDED.sort_order
WHERE catalog.addons.group_id = EXCLUDED.group_id;

-- ---------- Search and discovery (#20) ----------

-- name: SearchDishes :many
-- Dishes at the restaurants given (the customer's nearby list) whose words
-- start with what was typed (@words, a prefix tsquery such as "biry:*"), that
-- contain it, or, for 5+ letters, that are a near spelling ("biriyani").
-- With nothing typed, every dish that fits the diet filter. The best few per
-- restaurant, so one long menu can't fill the list.
-- Bounded by restaurant_id; menu_items_search and menu_items_name_trgm help.
SELECT id, restaurant_id, name, description, price_paise, is_veg, image_url, is_available,
       calories, protein_g, diet_tags, has_options, score
FROM (
    SELECT i.id, i.restaurant_id, i.name, i.description, i.price_paise, i.is_veg, i.image_url, i.is_available,
           i.calories, i.protein_g, i.diet_tags,
           (EXISTS (SELECT 1 FROM catalog.menu_variants v WHERE v.item_id = i.id)
            OR EXISTS (SELECT 1 FROM catalog.addon_groups g WHERE g.item_id = i.id))::bool AS has_options,
           s.score,
           row_number() OVER (PARTITION BY i.restaurant_id ORDER BY s.score DESC, i.is_available DESC, i.name) AS place
    FROM catalog.menu_items i
    CROSS JOIN LATERAL (SELECT (ts_rank(i.search, to_tsquery('simple', @words::text))
                                + word_similarity(@query::text, i.name))::float8 AS score) s
    WHERE i.restaurant_id = ANY(@restaurant_ids::uuid[])
      AND (@query::text = ''
           OR i.search @@ to_tsquery('simple', @words::text)
           OR i.name ILIKE '%' || @query::text || '%'
           OR (char_length(@query::text) >= 5 AND word_similarity(@query::text, i.name) >= 0.45))
      AND i.diet_tags @> @diet::text[]
      AND (NOT @only_veg::bool OR i.is_veg)
      AND (@max_calories::int = 0 OR i.calories <= @max_calories::int)
) d
WHERE d.place <= @per_restaurant::int
ORDER BY d.score DESC, d.name
LIMIT @max_results::int;

-- name: RestaurantsWithDiet :many
-- Which of these restaurants can serve a dish that fits the diet filter now.
SELECT DISTINCT restaurant_id
FROM catalog.menu_items
WHERE restaurant_id = ANY(@restaurant_ids::uuid[]) AND is_available
  AND diet_tags @> @diet::text[]
  AND (NOT @only_veg::bool OR is_veg)
  AND (@max_calories::int = 0 OR calories <= @max_calories::int);

-- name: ListBanners :many
SELECT id, title, subtitle, image_url, target_kind, target, starts_at, ends_at, is_active, sort_order, created_at
FROM catalog.banners
ORDER BY sort_order, created_at;

-- name: ListLiveBanners :many
-- Active banners; the date window is checked per request so the list can be cached.
SELECT id, title, subtitle, image_url, target_kind, target, starts_at, ends_at
FROM catalog.banners
WHERE is_active
ORDER BY sort_order, created_at;

-- name: CreateBanner :one
INSERT INTO catalog.banners (title, subtitle, target_kind, target, starts_at, ends_at, is_active, sort_order)
VALUES (@title, @subtitle, @target_kind, @target, sqlc.narg('starts_at'), sqlc.narg('ends_at'), @is_active,
        (SELECT coalesce(max(sort_order), 0) + 1 FROM catalog.banners))
RETURNING id;

-- name: UpdateBanner :execrows
UPDATE catalog.banners
SET title = @title, subtitle = @subtitle, target_kind = @target_kind, target = @target,
    starts_at = sqlc.narg('starts_at'), ends_at = sqlc.narg('ends_at'), is_active = @is_active
WHERE id = @id;

-- name: DeleteBanner :one
DELETE FROM catalog.banners WHERE id = @id RETURNING image_url;

-- name: GetBannerImage :one
SELECT image_url FROM catalog.banners WHERE id = @id;

-- name: SetBannerImage :execrows
UPDATE catalog.banners SET image_url = @image_url WHERE id = @id;

-- name: OrderBanners :execrows
UPDATE catalog.banners b SET sort_order = o.n
FROM unnest(@ids::uuid[]) WITH ORDINALITY AS o(id, n)
WHERE b.id = o.id;

-- name: RestaurantBilling :many
-- What settlements need about restaurants (#25): names, tax ids, bank, and the
-- commission agreed at sign-up. Restaurants added by staff have no application.
SELECT r.id, r.name, r.address, r.area,
       coalesce(a.legal_name, '')::text AS legal_name,
       coalesce(a.gstin, '')::text AS gstin,
       (coalesce(a.pan, '') <> '')::boolean AS has_pan,
       coalesce(a.fssai_number, '')::text AS fssai_number,
       coalesce(a.bank_holder_name, '')::text AS bank_holder_name,
       coalesce(a.bank_account_last4, '')::text AS bank_account_last4,
       coalesce(a.bank_ifsc, '')::text AS bank_ifsc,
       a.commission_bps
FROM catalog.restaurants r
LEFT JOIN catalog.applications a ON a.restaurant_id = r.id AND a.status = 'approved'
WHERE r.id = ANY(@ids::uuid[]);

-- name: SetRestaurantRating :execrows
-- From orders' order.rated events (#28): the average of every food rating.
UPDATE catalog.restaurants SET rating = @rating, rating_count = @rating_count, updated_at = now()
WHERE id = @id;

-- name: SetZoneIncident :execrows
-- The incident switch (#30): pause, extra minutes and an extra fee together.
UPDATE catalog.zones SET is_paused = @is_paused, pause_reason = @pause_reason,
    delay_minutes = @delay_minutes, delay_reason = @delay_reason, extra_fee_paise = @extra_fee_paise, updated_at = now()
WHERE id = @id;

-- ---------- Feature flags (#31) ----------

-- name: ListFlags :many
SELECT key, description, enabled, zones, groups, percent, updated_at, updated_by FROM catalog.flags ORDER BY key;

-- name: UpsertFlag :exec
INSERT INTO catalog.flags (key, description, enabled, zones, groups, percent, updated_by)
VALUES (@key, @description, @enabled, @zones, @groups, @percent, @updated_by)
ON CONFLICT (key) DO UPDATE SET description = EXCLUDED.description, enabled = EXCLUDED.enabled, zones = EXCLUDED.zones,
    groups = EXCLUDED.groups, percent = EXCLUDED.percent, updated_by = EXCLUDED.updated_by, updated_at = now();

-- name: DeleteFlag :execrows
DELETE FROM catalog.flags WHERE key = @key;

-- name: ListRestaurantsByIDs :many
-- Same columns as ListNearbyRestaurants, for restaurants already known by id.
SELECT
    r.id, r.slug, r.name, r.cuisines, r.area,
    r.avg_cost_for_two_paise, r.rating, r.rating_count, r.prep_time_minutes,
    r.is_pure_veg, r.is_accepting_orders, r.image_url,
    CASE WHEN r.busy_until > now() THEN r.busy_extra_minutes ELSE 0 END::int AS busy_minutes,
    ST_Y(r.location::geometry)::float8 AS lat,
    ST_X(r.location::geometry)::float8 AS lng,
    ST_Distance(r.location, ST_MakePoint(@lng::float8, @lat::float8)::geography)::float8 AS distance_m
FROM catalog.restaurants r
WHERE r.id = ANY(@ids::uuid[]);

-- name: ListFavourites :many
-- A customer's favourites, newest first. Dish columns are empty for restaurants.
SELECT f.id, f.restaurant_id, f.item_id,
       coalesce(i.name, '')::text AS name, coalesce(i.description, '')::text AS description,
       coalesce(i.price_paise, 0)::bigint AS price_paise, coalesce(i.is_veg, false)::bool AS is_veg,
       coalesce(i.is_available, false)::bool AS is_available, coalesce(i.image_url, '')::text AS image_url,
       (EXISTS (SELECT 1 FROM catalog.menu_variants v WHERE v.item_id = i.id)
        OR EXISTS (SELECT 1 FROM catalog.addon_groups g WHERE g.item_id = i.id))::bool AS has_options
FROM catalog.favourites f
LEFT JOIN catalog.menu_items i ON i.id = f.item_id
WHERE f.user_id = @user_id
ORDER BY f.created_at DESC, f.id;

-- name: CountFavourites :one
SELECT count(*) FROM catalog.favourites WHERE user_id = @user_id;

-- name: AddFavouriteRestaurant :execrows
INSERT INTO catalog.favourites (user_id, restaurant_id)
SELECT @user_id, r.id FROM catalog.restaurants r WHERE r.id = @restaurant_id
ON CONFLICT (user_id, restaurant_id) WHERE item_id IS NULL DO UPDATE SET user_id = excluded.user_id;

-- name: AddFavouriteItem :execrows
INSERT INTO catalog.favourites (user_id, restaurant_id, item_id)
SELECT @user_id, i.restaurant_id, i.id FROM catalog.menu_items i WHERE i.id = @item_id
ON CONFLICT (user_id, item_id) WHERE item_id IS NOT NULL DO UPDATE SET user_id = excluded.user_id;

-- name: RemoveFavouriteRestaurant :exec
DELETE FROM catalog.favourites WHERE user_id = @user_id AND restaurant_id = @restaurant_id AND item_id IS NULL;

-- name: RemoveFavouriteItem :exec
DELETE FROM catalog.favourites WHERE user_id = @user_id AND item_id = @item_id::uuid;

-- name: ListFavouriteLists :many
-- A customer's collections with what is in each, in one query.
SELECT l.id, l.name,
       coalesce(array_agg(e.favourite_id ORDER BY e.added_at DESC) FILTER (WHERE e.favourite_id IS NOT NULL), '{}')::uuid[] AS favourite_ids
FROM catalog.favourite_lists l
LEFT JOIN catalog.favourite_list_entries e ON e.list_id = l.id
WHERE l.user_id = @user_id
GROUP BY l.id
ORDER BY l.created_at, l.id;

-- name: CountFavouriteLists :one
SELECT count(*) FROM catalog.favourite_lists WHERE user_id = @user_id;

-- name: CreateFavouriteList :one
INSERT INTO catalog.favourite_lists (user_id, name) VALUES (@user_id, @name) RETURNING id;

-- name: RenameFavouriteList :execrows
UPDATE catalog.favourite_lists SET name = @name WHERE id = @id AND user_id = @user_id;

-- name: DeleteFavouriteList :exec
DELETE FROM catalog.favourite_lists WHERE id = @id AND user_id = @user_id;

-- name: AddToFavouriteList :execrows
-- Both the collection and the favourite must be the caller's.
INSERT INTO catalog.favourite_list_entries (list_id, favourite_id)
SELECT l.id, f.id FROM catalog.favourite_lists l JOIN catalog.favourites f ON f.user_id = l.user_id
WHERE l.id = @list_id AND f.id = @favourite_id AND l.user_id = @user_id
ON CONFLICT (list_id, favourite_id) DO UPDATE SET added_at = catalog.favourite_list_entries.added_at;

-- name: RemoveFromFavouriteList :exec
DELETE FROM catalog.favourite_list_entries e USING catalog.favourite_lists l
WHERE e.list_id = l.id AND l.id = @list_id AND l.user_id = @user_id AND e.favourite_id = @favourite_id;

-- Sponsored listings (#46)

-- name: GetSetting :one
SELECT value FROM catalog.settings WHERE key = $1;

-- name: PutSetting :exec
INSERT INTO catalog.settings (key, value, updated_by, updated_at) VALUES (@key, @value, @updated_by, now())
ON CONFLICT (key) DO UPDATE SET value = EXCLUDED.value, updated_by = EXCLUDED.updated_by, updated_at = now();

-- name: LiveAds :many
-- Ads that may show on a day, with what the day has cost so far.
SELECT c.id, c.restaurant_id, c.bid_paise, c.daily_budget_paise, c.in_home, c.in_search,
       coalesce(d.spend_paise, 0)::bigint AS spend_paise
FROM catalog.ad_campaigns c
LEFT JOIN catalog.ad_days d ON d.campaign_id = c.id AND d.day = @day
WHERE c.status = 'running' AND c.starts_on <= @day AND (c.ends_on IS NULL OR c.ends_on >= @day);

-- name: EndOldAds :exec
UPDATE catalog.ad_campaigns SET status = 'ended', updated_at = now()
WHERE restaurant_id = @restaurant_id AND status IN ('review', 'running', 'paused') AND ends_on < @day;

-- name: CreateAd :one
INSERT INTO catalog.ad_campaigns (restaurant_id, bid_paise, daily_budget_paise, in_home, in_search, starts_on, ends_on, created_by)
VALUES (@restaurant_id, @bid_paise, @daily_budget_paise, @in_home, @in_search, @starts_on, @ends_on, @created_by)
RETURNING *;

-- name: LockAd :one
SELECT * FROM catalog.ad_campaigns WHERE id = $1 FOR UPDATE;

-- name: ChangeAd :one
UPDATE catalog.ad_campaigns
SET bid_paise = @bid_paise, daily_budget_paise = @daily_budget_paise, in_home = @in_home, in_search = @in_search,
    ends_on = @ends_on, status = @status, updated_at = now()
WHERE id = @id
RETURNING *;

-- name: DecideAd :one
UPDATE catalog.ad_campaigns SET status = @status, note = @note, decided_by = @decided_by, decided_at = now(), updated_at = now()
WHERE id = @id
RETURNING *;

-- name: RestaurantAds :many
SELECT * FROM catalog.ad_campaigns WHERE restaurant_id = @restaurant_id ORDER BY created_at DESC LIMIT 20;

-- name: RestaurantAdDays :many
SELECT d.day, sum(d.shown)::bigint AS shown, sum(d.clicks)::bigint AS clicks, sum(d.spend_paise)::bigint AS spend_paise,
       sum(d.orders)::bigint AS orders, sum(d.sales_paise)::bigint AS sales_paise
FROM catalog.ad_days d JOIN catalog.ad_campaigns c ON c.id = d.campaign_id
WHERE c.restaurant_id = @restaurant_id AND d.day >= @since
GROUP BY d.day ORDER BY d.day DESC;

-- name: AdminAds :many
SELECT sqlc.embed(c), r.name, r.area, r.rating, r.rating_count,
       coalesce(d.shown, 0)::bigint AS shown, coalesce(d.clicks, 0)::bigint AS clicks, coalesce(d.spend_paise, 0)::bigint AS spend_paise,
       coalesce(d.orders, 0)::bigint AS orders, coalesce(d.sales_paise, 0)::bigint AS sales_paise
FROM catalog.ad_campaigns c
JOIN catalog.restaurants r ON r.id = c.restaurant_id
LEFT JOIN LATERAL (
    SELECT sum(x.shown) AS shown, sum(x.clicks) AS clicks, sum(x.spend_paise) AS spend_paise, sum(x.orders) AS orders, sum(x.sales_paise) AS sales_paise
    FROM catalog.ad_days x WHERE x.campaign_id = c.id AND x.day >= @since
) d ON true
WHERE (sqlc.narg(status)::text IS NULL OR c.status = sqlc.narg(status)::text)
ORDER BY c.created_at DESC, c.id
LIMIT @max_rows OFFSET @skip_rows;

-- name: AdTotals :one
SELECT coalesce(sum(shown), 0)::bigint AS shown, coalesce(sum(clicks), 0)::bigint AS clicks, coalesce(sum(spend_paise), 0)::bigint AS spend_paise,
       coalesce(sum(orders), 0)::bigint AS orders, coalesce(sum(sales_paise), 0)::bigint AS sales_paise,
       (SELECT count(*) FROM catalog.ad_campaigns WHERE status = 'review')::bigint AS waiting
FROM catalog.ad_days WHERE day >= @since;

-- name: LockAdVisitor :exec
SELECT pg_advisory_xact_lock(hashtextextended(encode(@visitor::bytea, 'hex'), 46));

-- name: AdClicksBefore :one
-- Whether this visitor was already charged for, and how many paid clicks came from the address.
SELECT EXISTS (SELECT 1 FROM catalog.ad_clicks a WHERE a.campaign_id = @campaign_id AND a.visitor = @visitor AND a.price_paise > 0 AND a.created_at > @since) AS seen,
       (SELECT count(*) FROM catalog.ad_clicks b WHERE b.address = @address AND b.price_paise > 0 AND b.created_at > @since)::bigint AS from_address;

-- name: EnsureAdDay :exec
INSERT INTO catalog.ad_days (campaign_id, day) VALUES (@campaign_id, @day) ON CONFLICT DO NOTHING;

-- name: ChargeAdClick :execrows
-- Adds one click only while the ad runs and the day still has budget for it.
UPDATE catalog.ad_days d SET clicks = clicks + 1, spend_paise = d.spend_paise + @price_paise
FROM catalog.ad_campaigns c
WHERE d.campaign_id = @campaign_id AND d.day = @day AND d.billed_at IS NULL AND c.id = d.campaign_id AND c.status = 'running'
  AND d.spend_paise + @price_paise <= c.daily_budget_paise;

-- name: InsertAdClick :exec
INSERT INTO catalog.ad_clicks (campaign_id, restaurant_id, placement, visitor, address, user_id, price_paise, day, created_at)
SELECT c.id, c.restaurant_id, @placement, @visitor, @address, @user_id, @price_paise, @day, @at FROM catalog.ad_campaigns c WHERE c.id = @campaign_id;

-- name: GetAd :one
SELECT * FROM catalog.ad_campaigns WHERE id = $1;

-- name: AddAdShown :exec
INSERT INTO catalog.ad_days (campaign_id, day, shown)
SELECT unnest(@campaign_ids::uuid[]), unnest(@days::date[]), unnest(@shown::bigint[])
ON CONFLICT (campaign_id, day) DO UPDATE SET shown = catalog.ad_days.shown + EXCLUDED.shown;

-- name: CreditAdOrder :exec
-- Ties a delivered order to the last ad click by that customer in the day
-- before it. A repeat of the same event changes nothing.
WITH hit AS (
    UPDATE catalog.ad_clicks SET order_id = @order_id
    WHERE id = (SELECT a.id FROM catalog.ad_clicks a
                WHERE a.user_id = @user_id::uuid AND a.restaurant_id = @restaurant_id AND a.created_at <= @at AND a.created_at > @since
                ORDER BY a.created_at DESC LIMIT 1)
      AND order_id IS NULL
      AND NOT EXISTS (SELECT 1 FROM catalog.ad_clicks b WHERE b.order_id = @order_id)
    RETURNING campaign_id, day
)
UPDATE catalog.ad_days d SET orders = d.orders + 1, sales_paise = d.sales_paise + @sales_paise
FROM hit WHERE d.campaign_id = hit.campaign_id AND d.day = hit.day;

-- name: UnbilledAdDays :many
SELECT d.campaign_id, c.restaurant_id, d.day, d.clicks, d.spend_paise
FROM catalog.ad_days d JOIN catalog.ad_campaigns c ON c.id = d.campaign_id
WHERE d.billed_at IS NULL AND d.spend_paise > 0 AND d.day < @before
ORDER BY d.day, d.campaign_id LIMIT 500;

-- name: MarkAdDaysBilled :exec
UPDATE catalog.ad_days d SET billed_at = now()
FROM (SELECT unnest(@campaign_ids::uuid[]) AS campaign_id, unnest(@days::date[]) AS day) x
WHERE d.campaign_id = x.campaign_id AND d.day = x.day AND d.billed_at IS NULL;

-- name: DeleteOldAdClicks :execrows
DELETE FROM catalog.ad_clicks WHERE created_at < @before;

-- ---------- Business insights (#47) ----------

-- name: AddMenuVisits :exec
-- Restaurants that do not exist are skipped, so a made-up id can't stop the batch.
INSERT INTO catalog.menu_visits (restaurant_id, day, menu, cart)
SELECT v.restaurant_id, v.day, v.menu, v.cart
FROM (SELECT unnest(@restaurant_ids::uuid[]) AS restaurant_id, unnest(@days::date[]) AS day,
             unnest(@menus::bigint[]) AS menu, unnest(@carts::bigint[]) AS cart) v
JOIN catalog.restaurants r ON r.id = v.restaurant_id
ON CONFLICT (restaurant_id, day) DO UPDATE
SET menu = catalog.menu_visits.menu + EXCLUDED.menu, cart = catalog.menu_visits.cart + EXCLUDED.cart;

-- name: ListMenuVisits :many
SELECT day, menu, cart FROM catalog.menu_visits WHERE restaurant_id = @restaurant_id AND day >= @from_day ORDER BY day;

-- name: SimilarOutlets :many
-- Restaurants within 10 km, nearest first, and whether each is like this one:
-- a shared cuisine and a price for two between half and double.
SELECT p.id, p.rating::float8 AS rating, p.rating_count,
       ST_Distance(p.location, me.location)::float8 AS distance_m,
       (p.cuisines && me.cuisines
        AND p.avg_cost_for_two_paise BETWEEN me.avg_cost_for_two_paise / 2 AND me.avg_cost_for_two_paise * 2)::boolean AS alike
FROM catalog.restaurants me
JOIN catalog.restaurants p ON p.id <> me.id AND ST_DWithin(p.location, me.location, 10000)
WHERE me.id = @id
ORDER BY ST_Distance(p.location, me.location) LIMIT 300;

-- ---------- POS menu sync (#48) ----------

-- name: LockMenu :exec
-- One sync of a menu at a time.
SELECT pg_advisory_xact_lock(hashtextextended(@restaurant_id::text, 48));

-- name: ListPosCodes :many
SELECT id, pos_code::text AS pos_code FROM catalog.menu_items WHERE restaurant_id = @restaurant_id AND pos_code IS NOT NULL;

-- name: SetPosItem :exec
UPDATE catalog.menu_items SET pos_code = @pos_code::text, is_available = @is_available, sort_order = @sort_order
WHERE id = @id AND restaurant_id = @restaurant_id;

-- name: HidePosItems :execrows
-- Dishes the till no longer has. Dishes made only in our editor have no code and stay.
UPDATE catalog.menu_items SET is_available = false
WHERE restaurant_id = @restaurant_id AND pos_code IS NOT NULL AND is_available AND NOT (id = ANY(@keep::uuid[]));

-- name: SetPosStock :many
UPDATE catalog.menu_items i SET is_available = s.available
FROM (SELECT unnest(@codes::text[]) AS code, unnest(@available::boolean[]) AS available) s
WHERE i.restaurant_id = @restaurant_id AND i.pos_code = s.code
RETURNING s.code::text;
