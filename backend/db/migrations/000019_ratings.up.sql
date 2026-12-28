-- #28: ratings and reviews after delivery, restaurant replies, moderation,
-- and tips added after delivery.

CREATE TABLE orders.ratings (
    order_id        uuid PRIMARY KEY REFERENCES orders.orders (id) ON DELETE CASCADE,
    order_code      text NOT NULL,
    customer_id     uuid NOT NULL,
    restaurant_id   uuid NOT NULL,
    rider_id        uuid,
    food_stars      smallint NOT NULL CHECK (food_stars BETWEEN 1 AND 5),
    delivery_stars  smallint CHECK (delivery_stars BETWEEN 1 AND 5),
    food_tags       text[] NOT NULL DEFAULT '{}',
    delivery_tags   text[] NOT NULL DEFAULT '{}',
    review          text NOT NULL DEFAULT '',
    -- none (stars only), published, pending (waits for a moderator), hidden
    review_status   text NOT NULL DEFAULT 'none' CHECK (review_status IN ('none', 'published', 'pending', 'hidden')),
    flag_reason     text NOT NULL DEFAULT '',
    reply           text NOT NULL DEFAULT '',
    reply_at        timestamptz,
    moderated_by    uuid,
    moderated_at    timestamptz,
    created_at      timestamptz NOT NULL DEFAULT now(),
    updated_at      timestamptz NOT NULL DEFAULT now()
);
-- Restaurant aggregates and its ratings page, newest first.
CREATE INDEX ratings_restaurant ON orders.ratings (restaurant_id, created_at DESC);
-- Public reviews with text.
CREATE INDEX ratings_published ON orders.ratings (restaurant_id, created_at DESC) WHERE review_status = 'published';
-- The moderation queue, oldest first.
CREATE INDEX ratings_pending ON orders.ratings (created_at) WHERE review_status = 'pending';
-- A rider's own average.
CREATE INDEX ratings_rider ON orders.ratings (rider_id, created_at DESC) WHERE delivery_stars IS NOT NULL;

-- A tip added after delivery (at most one per order, besides the checkout tip).
CREATE TABLE orders.tips (
    order_id     uuid PRIMARY KEY REFERENCES orders.orders (id) ON DELETE CASCADE,
    order_code   text NOT NULL,
    customer_id  uuid NOT NULL,
    rider_id     uuid NOT NULL,
    amount_paise bigint NOT NULL CHECK (amount_paise > 0),
    method       text NOT NULL CHECK (method IN ('wallet', 'online')),
    status       text NOT NULL DEFAULT 'pending' CHECK (status IN ('pending', 'paid')),
    created_at   timestamptz NOT NULL DEFAULT now(),
    paid_at      timestamptz
);
CREATE INDEX tips_rider ON orders.tips (rider_id, paid_at DESC) WHERE status = 'paid';

-- An online payment is for an order or for a tip on it.
ALTER TABLE payments.payments ADD COLUMN purpose text NOT NULL DEFAULT 'order' CHECK (purpose IN ('order', 'tip'));

-- A tip paid twice goes back on its own refund.
ALTER TABLE payments.refunds DROP CONSTRAINT IF EXISTS refunds_kind_check;
ALTER TABLE payments.refunds ADD CONSTRAINT refunds_kind_check CHECK (kind IN ('order', 'support', 'tip'));

ALTER TABLE payments.wallet_txns DROP CONSTRAINT IF EXISTS wallet_txns_kind_check;
ALTER TABLE payments.wallet_txns ADD CONSTRAINT wallet_txns_kind_check CHECK (kind IN ('refund', 'support_refund', 'order_payment', 'tip', 'adjustment'));
