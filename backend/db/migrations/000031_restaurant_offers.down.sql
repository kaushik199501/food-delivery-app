DROP INDEX orders.coupons_by_restaurant;
ALTER TABLE orders.coupons DROP CONSTRAINT coupons_self_serve_funding, DROP CONSTRAINT coupons_new_here_restaurant,
    DROP COLUMN self_serve, DROP COLUMN stopped, DROP COLUMN new_here_only;
