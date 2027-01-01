DROP TABLE orders.pos_deliveries;
DROP TABLE orders.pos_webhooks;
DROP TABLE orders.pos_keys;
DROP INDEX catalog.menu_items_pos_code;
ALTER TABLE catalog.menu_items DROP COLUMN pos_code;
