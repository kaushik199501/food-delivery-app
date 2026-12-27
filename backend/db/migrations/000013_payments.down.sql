DROP SCHEMA IF EXISTS payments CASCADE;
DROP INDEX IF EXISTS orders.orders_awaiting_payment;
ALTER TABLE orders.orders DROP COLUMN IF EXISTS payment_expires_at, DROP COLUMN IF EXISTS refund_to;
-- Keep the orders: unpaid ones become cancelled, wallet-paid ones count as online.
UPDATE orders.orders SET status = 'cancelled' WHERE status = 'awaiting_payment';
UPDATE orders.orders SET payment_method = 'online' WHERE payment_method = 'wallet';
ALTER TABLE orders.orders DROP CONSTRAINT orders_status_check,
    ADD CONSTRAINT orders_status_check CHECK (status IN ('placed', 'accepted', 'ready', 'picked_up', 'delivered', 'rejected', 'cancelled'));
ALTER TABLE orders.orders DROP CONSTRAINT orders_payment_method_check,
    ADD CONSTRAINT orders_payment_method_check CHECK (payment_method IN ('cod', 'online'));
