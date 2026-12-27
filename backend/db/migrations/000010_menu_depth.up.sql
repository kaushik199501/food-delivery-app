-- Menu depth (#19): sizes, add-ons, photos, timings and food marks.

ALTER TABLE catalog.menu_items
    ADD COLUMN contains_egg    boolean NOT NULL DEFAULT false,
    ADD COLUMN spice_level     smallint NOT NULL DEFAULT 0 CHECK (spice_level BETWEEN 0 AND 3),
    ADD COLUMN allergens       text[] NOT NULL DEFAULT '{}',
    -- Served only between these times (Kolkata); NULL = whenever the restaurant is open.
    ADD COLUMN available_from  time,
    ADD COLUMN available_until time,
    ADD COLUMN created_at      timestamptz NOT NULL DEFAULT now(),
    ADD CONSTRAINT menu_items_window CHECK ((available_from IS NULL) = (available_until IS NULL));

ALTER TABLE catalog.menu_categories
    ADD COLUMN available_from  time,
    ADD COLUMN available_until time,
    ADD CONSTRAINT menu_categories_window CHECK ((available_from IS NULL) = (available_until IS NULL));

-- Sizes such as Half / Full. An item with sizes is ordered by picking exactly one.
CREATE TABLE catalog.menu_variants (
    id          uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    item_id     uuid NOT NULL REFERENCES catalog.menu_items (id) ON DELETE CASCADE,
    name        text NOT NULL,
    price_paise bigint NOT NULL CHECK (price_paise > 0),
    sort_order  integer NOT NULL DEFAULT 0
);
CREATE INDEX menu_variants_item ON catalog.menu_variants (item_id, sort_order);

-- Add-on groups such as "Extra toppings (choose up to 3)".
CREATE TABLE catalog.addon_groups (
    id          uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    item_id     uuid NOT NULL REFERENCES catalog.menu_items (id) ON DELETE CASCADE,
    name        text NOT NULL,
    min_select  integer NOT NULL DEFAULT 0 CHECK (min_select >= 0),
    max_select  integer NOT NULL CHECK (max_select >= 1),
    sort_order  integer NOT NULL DEFAULT 0,
    CHECK (min_select <= max_select)
);
CREATE INDEX addon_groups_item ON catalog.addon_groups (item_id, sort_order);

CREATE TABLE catalog.addons (
    id           uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    group_id     uuid NOT NULL REFERENCES catalog.addon_groups (id) ON DELETE CASCADE,
    name         text NOT NULL,
    price_paise  bigint NOT NULL DEFAULT 0 CHECK (price_paise >= 0),
    is_veg       boolean NOT NULL DEFAULT true,
    is_available boolean NOT NULL DEFAULT true,
    sort_order   integer NOT NULL DEFAULT 0
);
CREATE INDEX addons_group ON catalog.addons (group_id, sort_order);

-- Orders keep what was chosen, as text for people and as IDs to order again.
ALTER TABLE orders.order_items
    ADD COLUMN options    text NOT NULL DEFAULT '',
    ADD COLUMN variant_id uuid,
    ADD COLUMN addon_ids  uuid[] NOT NULL DEFAULT '{}';
