-- Catalog service: restaurants and menus.
-- Each service owns its own Postgres schema; services never read each other's tables.
CREATE EXTENSION IF NOT EXISTS postgis;
CREATE EXTENSION IF NOT EXISTS pg_trgm;

CREATE SCHEMA IF NOT EXISTS catalog;

CREATE TABLE catalog.restaurants (
    id                     uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    slug                   text NOT NULL UNIQUE,
    name                   text NOT NULL,
    description            text NOT NULL DEFAULT '',
    cuisines               text[] NOT NULL DEFAULT '{}',
    address                text NOT NULL,
    area                   text NOT NULL,
    location               geography(Point, 4326) NOT NULL,
    avg_cost_for_two_paise bigint NOT NULL CHECK (avg_cost_for_two_paise >= 0),
    rating                 numeric(2, 1) NOT NULL DEFAULT 0 CHECK (rating BETWEEN 0 AND 5),
    rating_count           integer NOT NULL DEFAULT 0,
    prep_time_minutes      integer NOT NULL DEFAULT 20 CHECK (prep_time_minutes > 0),
    is_pure_veg            boolean NOT NULL DEFAULT false,
    is_accepting_orders    boolean NOT NULL DEFAULT true,
    image_url              text NOT NULL DEFAULT '',
    created_at             timestamptz NOT NULL DEFAULT now(),
    updated_at             timestamptz NOT NULL DEFAULT now()
);

-- Nearby search filters and sorts by distance.
CREATE INDEX restaurants_location_gist ON catalog.restaurants USING gist (location);
-- Fuzzy name search and cuisine filter.
CREATE INDEX restaurants_name_trgm ON catalog.restaurants USING gin (name gin_trgm_ops);
CREATE INDEX restaurants_cuisines_gin ON catalog.restaurants USING gin (cuisines);

CREATE TABLE catalog.menu_categories (
    id            uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    restaurant_id uuid NOT NULL REFERENCES catalog.restaurants (id) ON DELETE CASCADE,
    name          text NOT NULL,
    sort_order    integer NOT NULL DEFAULT 0
);

CREATE INDEX menu_categories_restaurant_sort ON catalog.menu_categories (restaurant_id, sort_order);

CREATE TABLE catalog.menu_items (
    id            uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    restaurant_id uuid NOT NULL REFERENCES catalog.restaurants (id) ON DELETE CASCADE,
    category_id   uuid NOT NULL REFERENCES catalog.menu_categories (id) ON DELETE CASCADE,
    name          text NOT NULL,
    description   text NOT NULL DEFAULT '',
    price_paise   bigint NOT NULL CHECK (price_paise > 0),
    is_veg        boolean NOT NULL,
    is_available  boolean NOT NULL DEFAULT true,
    image_url     text NOT NULL DEFAULT '',
    sort_order    integer NOT NULL DEFAULT 0
);

-- The whole menu is loaded in one query per restaurant, ordered for display.
CREATE INDEX menu_items_restaurant_category_sort ON catalog.menu_items (restaurant_id, category_id, sort_order);
CREATE INDEX menu_items_category ON catalog.menu_items (category_id);
