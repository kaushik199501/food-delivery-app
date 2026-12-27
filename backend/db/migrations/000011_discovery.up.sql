-- Search and discovery (#20).

-- Dish search: words in the name and description (simple config: works for
-- English, Bengali and Hindi words alike, no stemming), plus trigram for typos
-- and partial words ("biriyani", "biry").
ALTER TABLE catalog.menu_items
    ADD COLUMN search tsvector GENERATED ALWAYS AS (to_tsvector('simple', name || ' ' || description)) STORED;
CREATE INDEX menu_items_search ON catalog.menu_items USING gin (search);
CREATE INDEX menu_items_name_trgm ON catalog.menu_items USING gin (name gin_trgm_ops);

-- Home banners, managed by admins.
CREATE TABLE catalog.banners (
    id          uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    title       text NOT NULL CHECK (char_length(title) BETWEEN 2 AND 60),
    subtitle    text NOT NULL DEFAULT '' CHECK (char_length(subtitle) <= 120),
    image_url   text NOT NULL DEFAULT '',
    -- What a tap opens: a restaurant (id), a cuisine, a collection or a search.
    target_kind text NOT NULL CHECK (target_kind IN ('restaurant', 'cuisine', 'collection', 'search')),
    target      text NOT NULL CHECK (char_length(target) BETWEEN 1 AND 80),
    starts_at   timestamptz,
    ends_at     timestamptz,
    is_active   boolean NOT NULL DEFAULT true,
    sort_order  int NOT NULL DEFAULT 0,
    created_at  timestamptz NOT NULL DEFAULT now(),
    CHECK (starts_at IS NULL OR ends_at IS NULL OR starts_at < ends_at)
);
-- The home feed reads active banners in order.
CREATE INDEX banners_live ON catalog.banners (sort_order, created_at) WHERE is_active;

-- Cuisines are compared lower case everywhere (chips, filters, search).
UPDATE catalog.restaurants
SET cuisines = ARRAY(SELECT DISTINCT lower(btrim(c)) FROM unnest(cuisines) AS c)
WHERE cuisines::text <> lower(cuisines::text);
UPDATE catalog.applications
SET cuisines = ARRAY(SELECT DISTINCT lower(btrim(c)) FROM unnest(cuisines) AS c)
WHERE cuisines::text <> lower(cuisines::text);
