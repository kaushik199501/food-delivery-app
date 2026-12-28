DROP INDEX IF EXISTS orders.orders_customer_refunds;
ALTER TABLE orders.orders
    DROP COLUMN eta_minutes, DROP COLUMN travel_minutes, DROP COLUMN fault, DROP COLUMN refund_paise,
    DROP COLUMN restaurant_compensated, DROP COLUMN restaurant_penalty_paise;
ALTER TABLE catalog.zones DROP CONSTRAINT zones_delay_has_reason, DROP COLUMN delay_minutes, DROP COLUMN delay_reason;
ALTER TABLE catalog.restaurants DROP COLUMN busy_extra_minutes, DROP COLUMN busy_until;
