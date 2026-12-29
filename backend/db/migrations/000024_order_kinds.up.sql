-- Scheduled orders (#35), pickup (#36) and orders for someone else (#37).

-- Kitchens without a counter (cloud kitchens) can turn pickup off.
ALTER TABLE catalog.restaurants ADD COLUMN offers_pickup boolean NOT NULL DEFAULT true;

ALTER TABLE orders.orders
    ADD COLUMN fulfilment     text NOT NULL DEFAULT 'delivery' CHECK (fulfilment IN ('delivery', 'pickup')),
    -- Start of the half-hour slot the customer picked; NULL = as soon as possible.
    ADD COLUMN scheduled_for  timestamptz,
    -- When a scheduled order goes to the kitchen: in time to accept, cook and travel.
    ADD COLUMN release_at     timestamptz,
    ADD COLUMN receiver_name  text NOT NULL DEFAULT '',
    ADD COLUMN receiver_phone text NOT NULL DEFAULT '',
    ADD COLUMN gift_message   text NOT NULL DEFAULT '',
    ADD COLUMN hide_bill      boolean NOT NULL DEFAULT false,
    -- Secret in the receiver's tracking link.
    ADD COLUMN track_token    text,
    ADD CONSTRAINT orders_schedule_whole CHECK ((scheduled_for IS NULL) = (release_at IS NULL)),
    ADD CONSTRAINT orders_pickup_prepaid CHECK (fulfilment = 'delivery' OR payment_method <> 'cod'),
    ADD CONSTRAINT orders_hidden_bill_prepaid CHECK (NOT hide_bill OR payment_method <> 'cod'),
    DROP CONSTRAINT orders_status_check,
    ADD CONSTRAINT orders_status_check CHECK (status IN
        ('awaiting_payment', 'scheduled', 'placed', 'accepted', 'ready', 'picked_up', 'delivered', 'rejected', 'cancelled'));

CREATE INDEX orders_release ON orders.orders (release_at) WHERE status = 'scheduled';
CREATE UNIQUE INDEX orders_track_token ON orders.orders (track_token) WHERE track_token IS NOT NULL;
