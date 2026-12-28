DROP TABLE IF EXISTS dispatch.settings;
DROP TABLE IF EXISTS orders.settings;
DROP INDEX IF EXISTS catalog.restaurants_name;
DROP INDEX IF EXISTS identity.users_name_trgm;
DROP INDEX IF EXISTS identity.user_roles_role;
DROP INDEX IF EXISTS identity.users_created;
DROP INDEX IF EXISTS orders.orders_status_placed;
DROP INDEX IF EXISTS orders.orders_placed;
