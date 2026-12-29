-- POS integration (#48).

-- The restaurant's own code for a dish in its till.
ALTER TABLE catalog.menu_items ADD COLUMN pos_code text CHECK (pos_code IS NULL OR length(pos_code) BETWEEN 1 AND 64);
CREATE UNIQUE INDEX menu_items_pos_code ON catalog.menu_items (restaurant_id, pos_code) WHERE pos_code IS NOT NULL;

-- A key lets one till act for one outlet. Only the hash is kept.
CREATE TABLE orders.pos_keys (
    id            uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    restaurant_id uuid        NOT NULL,
    name          text        NOT NULL,
    hint          text        NOT NULL, -- the last characters, to tell keys apart
    hash          bytea       NOT NULL UNIQUE,
    created_by    uuid        NOT NULL,
    created_at    timestamptz NOT NULL DEFAULT now(),
    last_used_at  timestamptz,
    revoked_at    timestamptz
);
CREATE INDEX pos_keys_restaurant ON orders.pos_keys (restaurant_id, created_at) WHERE revoked_at IS NULL;

-- Where an outlet wants its orders sent. The signing secret is worked out
-- from the server's key and secret_version, so it isn't stored.
CREATE TABLE orders.pos_webhooks (
    restaurant_id  uuid PRIMARY KEY,
    url            text        NOT NULL,
    secret_version integer     NOT NULL DEFAULT 1,
    updated_at     timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE orders.pos_deliveries (
    id            uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    restaurant_id uuid        NOT NULL,
    order_id      uuid REFERENCES orders.orders (id) ON DELETE CASCADE, -- null for a test
    event         text        NOT NULL CHECK (event IN ('order.placed', 'order.updated', 'test')),
    order_status  text        NOT NULL DEFAULT '',
    created_at    timestamptz NOT NULL DEFAULT now(),
    attempts      integer     NOT NULL DEFAULT 0,
    next_at       timestamptz DEFAULT now(), -- null: delivered or given up
    delivered_at  timestamptz,
    response_code integer,
    error         text        NOT NULL DEFAULT ''
);
CREATE INDEX pos_deliveries_due ON orders.pos_deliveries (next_at) WHERE next_at IS NOT NULL;
CREATE INDEX pos_deliveries_restaurant ON orders.pos_deliveries (restaurant_id, created_at DESC);
CREATE INDEX pos_deliveries_order ON orders.pos_deliveries (order_id) WHERE order_id IS NOT NULL;
CREATE INDEX pos_deliveries_created ON orders.pos_deliveries (created_at);
