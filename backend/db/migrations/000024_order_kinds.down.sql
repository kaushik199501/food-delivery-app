UPDATE orders.orders SET status = 'placed' WHERE status = 'scheduled';
DROP INDEX orders.orders_release;
DROP INDEX orders.orders_track_token;
ALTER TABLE orders.orders
    DROP CONSTRAINT orders_status_check,
    ADD CONSTRAINT orders_status_check CHECK (status IN
        ('awaiting_payment', 'placed', 'accepted', 'ready', 'picked_up', 'delivered', 'rejected', 'cancelled')),
    DROP COLUMN fulfilment, DROP COLUMN scheduled_for, DROP COLUMN release_at,
    DROP COLUMN receiver_name, DROP COLUMN receiver_phone, DROP COLUMN gift_message,
    DROP COLUMN hide_bill, DROP COLUMN track_token;
ALTER TABLE catalog.restaurants DROP COLUMN offers_pickup;
