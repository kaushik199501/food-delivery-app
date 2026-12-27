-- Orders service: orders, their items, status history and the event outbox.
CREATE SCHEMA IF NOT EXISTS orders;

CREATE TABLE orders.orders (
    id                   uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    code                 text NOT NULL UNIQUE,                 -- short code people read out, e.g. "K7Q2-41"
    customer_id          uuid NOT NULL,
    restaurant_id        uuid NOT NULL,
    restaurant_name      text NOT NULL,
    restaurant_lat       float8 NOT NULL,
    restaurant_lng       float8 NOT NULL,
    status               text NOT NULL DEFAULT 'placed'
                         CHECK (status IN ('placed', 'accepted', 'ready', 'picked_up', 'delivered', 'rejected', 'cancelled')),
    items_total_paise    bigint NOT NULL CHECK (items_total_paise >= 0),
    delivery_fee_paise   bigint NOT NULL CHECK (delivery_fee_paise >= 0),
    platform_fee_paise   bigint NOT NULL CHECK (platform_fee_paise >= 0),
    tax_paise            bigint NOT NULL CHECK (tax_paise >= 0),
    tip_paise            bigint NOT NULL DEFAULT 0 CHECK (tip_paise >= 0),
    discount_paise       bigint NOT NULL DEFAULT 0 CHECK (discount_paise >= 0),
    total_paise          bigint NOT NULL CHECK (total_paise >= 0),
    payment_method       text NOT NULL CHECK (payment_method IN ('cod', 'online')),
    payment_status       text NOT NULL DEFAULT 'pending' CHECK (payment_status IN ('pending', 'paid', 'refunded')),
    delivery_address     text NOT NULL,
    delivery_lat         float8 NOT NULL,
    delivery_lng         float8 NOT NULL,
    delivery_note        text NOT NULL DEFAULT '',
    distance_m           integer NOT NULL,
    delivery_otp         text NOT NULL,                        -- customer reads it to the rider at the door
    pickup_otp           text NOT NULL,                        -- rider reads it to the restaurant at handover
    prep_time_minutes    integer,
    rider_id             uuid,
    cancel_reason        text NOT NULL DEFAULT '',
    idempotency_key      text NOT NULL,
    placed_at            timestamptz NOT NULL DEFAULT now(),
    accepted_at          timestamptz,
    ready_at             timestamptz,
    picked_up_at         timestamptz,
    delivered_at         timestamptz,
    closed_at            timestamptz,                          -- rejected or cancelled
    updated_at           timestamptz NOT NULL DEFAULT now(),
    UNIQUE (customer_id, idempotency_key)
);

-- Customer order history, newest first.
CREATE INDEX orders_customer_placed ON orders.orders (customer_id, placed_at DESC);
-- Restaurant live board: open orders per restaurant.
CREATE INDEX orders_restaurant_open ON orders.orders (restaurant_id, placed_at)
    WHERE status IN ('placed', 'accepted', 'ready');
-- Restaurant history and sales by day.
CREATE INDEX orders_restaurant_placed ON orders.orders (restaurant_id, placed_at DESC);
-- Rider's current trips.
CREATE INDEX orders_rider_open ON orders.orders (rider_id) WHERE status IN ('accepted', 'ready', 'picked_up');

CREATE TABLE orders.order_items (
    order_id          uuid NOT NULL REFERENCES orders.orders (id) ON DELETE CASCADE,
    line_no           integer NOT NULL,
    item_id           uuid NOT NULL,
    name              text NOT NULL,                           -- snapshot at order time
    unit_price_paise  bigint NOT NULL CHECK (unit_price_paise > 0),
    quantity          integer NOT NULL CHECK (quantity BETWEEN 1 AND 50),
    is_veg            boolean NOT NULL,
    PRIMARY KEY (order_id, line_no)
);

CREATE TABLE orders.status_events (
    id          bigserial PRIMARY KEY,
    order_id    uuid NOT NULL REFERENCES orders.orders (id) ON DELETE CASCADE,
    from_status text,
    to_status   text NOT NULL,
    actor_role  text NOT NULL,
    actor_id    uuid,
    note        text NOT NULL DEFAULT '',
    at          timestamptz NOT NULL DEFAULT now()
);

CREATE INDEX status_events_order ON orders.status_events (order_id, id);

-- Transactional outbox: events are written in the same transaction as the
-- change, then published to Kafka by a background loop. Nothing is lost if
-- Kafka is down.
CREATE TABLE orders.outbox (
    id           bigserial PRIMARY KEY,
    topic        text NOT NULL,
    key          text NOT NULL,
    payload      jsonb NOT NULL,
    created_at   timestamptz NOT NULL DEFAULT now(),
    published_at timestamptz
);

CREATE INDEX outbox_unpublished ON orders.outbox (id) WHERE published_at IS NULL;
