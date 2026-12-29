-- Repeat-customer cohorts (#54) find each customer's first delivered order.
-- Reads the index alone, in customer order, so it needs no sort.
CREATE INDEX orders_customer_delivered ON orders.orders (customer_id, placed_at) INCLUDE (zone_id) WHERE status = 'delivered';
