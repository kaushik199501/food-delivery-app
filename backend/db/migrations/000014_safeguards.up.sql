-- Order safeguards (#23): honest ETAs (busy kitchens, zone delays), who caused
-- a failed order and what that means for the money.

-- A busy kitchen adds minutes instead of going offline, until busy_until.
ALTER TABLE catalog.restaurants
    ADD COLUMN busy_extra_minutes smallint NOT NULL DEFAULT 0 CHECK (busy_extra_minutes BETWEEN 0 AND 60),
    ADD COLUMN busy_until timestamptz;

-- Rain, high demand, traffic or a festival slows every delivery in a zone.
ALTER TABLE catalog.zones
    ADD COLUMN delay_minutes smallint NOT NULL DEFAULT 0 CHECK (delay_minutes BETWEEN 0 AND 60),
    ADD COLUMN delay_reason text NOT NULL DEFAULT ''
        CHECK (delay_reason IN ('', 'rain', 'demand', 'traffic', 'festival')),
    ADD CONSTRAINT zones_delay_has_reason CHECK ((delay_minutes = 0) = (delay_reason = ''));

ALTER TABLE orders.orders
    -- The promise made at checkout: total minutes and the travel part of it,
    -- so "arriving by" can move with the restaurant's actual prep time.
    ADD COLUMN eta_minutes integer NOT NULL DEFAULT 0,
    ADD COLUMN travel_minutes integer NOT NULL DEFAULT 0,
    -- For cancelled and rejected orders: who caused it, and the money outcome.
    ADD COLUMN fault text NOT NULL DEFAULT ''
        CHECK (fault IN ('', 'customer', 'restaurant', 'rider', 'platform')),
    ADD COLUMN refund_paise bigint NOT NULL DEFAULT 0 CHECK (refund_paise >= 0),
    -- The restaurant made the food and is paid for it although nobody ate it.
    ADD COLUMN restaurant_compensated boolean NOT NULL DEFAULT false,
    ADD COLUMN restaurant_penalty_paise bigint NOT NULL DEFAULT 0 CHECK (restaurant_penalty_paise >= 0);

-- Per-customer monthly refund limits count these.
CREATE INDEX orders_customer_refunds ON orders.orders (customer_id, closed_at) WHERE refund_paise > 0;

-- Older cancelled/rejected orders: the whole amount went back if it was refunded.
UPDATE orders.orders SET refund_paise = total_paise WHERE payment_status = 'refunded';
UPDATE orders.orders SET fault = CASE status WHEN 'rejected' THEN 'restaurant' ELSE 'customer' END
WHERE status IN ('cancelled', 'rejected');
