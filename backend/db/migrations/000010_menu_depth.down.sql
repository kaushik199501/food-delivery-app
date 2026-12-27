ALTER TABLE orders.order_items DROP COLUMN options, DROP COLUMN variant_id, DROP COLUMN addon_ids;
DROP TABLE IF EXISTS catalog.addons;
DROP TABLE IF EXISTS catalog.addon_groups;
DROP TABLE IF EXISTS catalog.menu_variants;
ALTER TABLE catalog.menu_categories DROP CONSTRAINT menu_categories_window,
    DROP COLUMN available_from, DROP COLUMN available_until;
ALTER TABLE catalog.menu_items DROP CONSTRAINT menu_items_window,
    DROP COLUMN contains_egg, DROP COLUMN spice_level, DROP COLUMN allergens,
    DROP COLUMN available_from, DROP COLUMN available_until, DROP COLUMN created_at;
