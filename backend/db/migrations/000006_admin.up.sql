-- Admin panel: lists across the whole platform and admin-managed business rules.

-- Admin order list: newest first, optionally by status.
CREATE INDEX orders_placed ON orders.orders (placed_at DESC);
CREATE INDEX orders_status_placed ON orders.orders (status, placed_at DESC);

-- Admin user list: newest first, optionally by role.
CREATE INDEX users_created ON identity.users (created_at DESC);
CREATE INDEX user_roles_role ON identity.user_roles (role, user_id);
-- Search users by name.
CREATE EXTENSION IF NOT EXISTS pg_trgm;
CREATE INDEX users_name_trgm ON identity.users USING gin (full_name gin_trgm_ops);

-- Admin restaurant list, sorted by name.
CREATE INDEX restaurants_name ON catalog.restaurants (name);

-- Business rules an admin can change without a deploy. One JSON document per
-- key; the service fills anything missing from its built-in defaults.
CREATE TABLE orders.settings (
    key        text PRIMARY KEY,
    value      jsonb NOT NULL,
    updated_by uuid,
    updated_at timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE dispatch.settings (
    key        text PRIMARY KEY,
    value      jsonb NOT NULL,
    updated_by uuid,
    updated_at timestamptz NOT NULL DEFAULT now()
);
