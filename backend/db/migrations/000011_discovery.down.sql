DROP TABLE IF EXISTS catalog.banners;
DROP INDEX IF EXISTS catalog.menu_items_name_trgm;
DROP INDEX IF EXISTS catalog.menu_items_search;
ALTER TABLE catalog.menu_items DROP COLUMN IF EXISTS search;
