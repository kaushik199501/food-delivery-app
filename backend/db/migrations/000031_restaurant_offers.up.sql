-- Self-serve offers (#45): coupons that owners make for their own outlet.

ALTER TABLE orders.coupons
    -- Made by the restaurant itself (always paid by it), so it may also change it.
    ADD COLUMN self_serve boolean NOT NULL DEFAULT false,
    -- Switched off by our team: the restaurant can't switch it back on.
    ADD COLUMN stopped boolean NOT NULL DEFAULT false,
    -- Only customers who have never ordered from this restaurant.
    ADD COLUMN new_here_only boolean NOT NULL DEFAULT false,
    ADD CONSTRAINT coupons_self_serve_funding CHECK (NOT self_serve OR (funded_by = 'restaurant' AND restaurant_id IS NOT NULL)),
    ADD CONSTRAINT coupons_new_here_restaurant CHECK (NOT new_here_only OR restaurant_id IS NOT NULL);

-- The owner's list, ended ones included.
CREATE INDEX coupons_by_restaurant ON orders.coupons (restaurant_id, created_at DESC) WHERE restaurant_id IS NOT NULL;
