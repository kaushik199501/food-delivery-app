-- #21: more fees on the bill, and coupons.

ALTER TABLE orders.orders
    ADD COLUMN small_cart_fee_paise      bigint NOT NULL DEFAULT 0 CHECK (small_cart_fee_paise >= 0),
    ADD COLUMN surge_fee_paise           bigint NOT NULL DEFAULT 0 CHECK (surge_fee_paise >= 0),
    ADD COLUMN surge_reason              text   NOT NULL DEFAULT '',
    ADD COLUMN food_tax_paise            bigint NOT NULL DEFAULT 0 CHECK (food_tax_paise >= 0),
    -- The part of discount_paise the restaurant pays for (the rest is the platform's).
    ADD COLUMN restaurant_discount_paise bigint NOT NULL DEFAULT 0 CHECK (restaurant_discount_paise >= 0),
    ADD COLUMN coupon_code               text   NOT NULL DEFAULT '',
    ADD CONSTRAINT restaurant_discount_within CHECK (restaurant_discount_paise <= discount_paise);

CREATE TABLE orders.coupons (
    id                 uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    code               text NOT NULL UNIQUE CHECK (code ~ '^[A-Z0-9]{3,20}$'),
    title              text NOT NULL CHECK (char_length(title) BETWEEN 3 AND 60),
    description        text NOT NULL DEFAULT '' CHECK (char_length(description) <= 200),
    kind               text NOT NULL CHECK (kind IN ('percent', 'flat', 'free_delivery')),
    -- percent: basis points (1000 = 10%); flat: paise; free_delivery: 0.
    value              bigint NOT NULL DEFAULT 0 CHECK (value >= 0),
    max_discount_paise bigint NOT NULL DEFAULT 0 CHECK (max_discount_paise >= 0), -- 0 = no cap
    min_order_paise    bigint NOT NULL DEFAULT 0 CHECK (min_order_paise >= 0),
    funded_by          text NOT NULL CHECK (funded_by IN ('platform', 'restaurant')),
    restaurant_id      uuid,                                   -- NULL = every restaurant
    per_user_limit     integer NOT NULL DEFAULT 1 CHECK (per_user_limit BETWEEN 1 AND 100),
    total_limit        integer CHECK (total_limit > 0),        -- NULL = no limit
    first_order_only   boolean NOT NULL DEFAULT false,
    -- Public coupons are listed in the cart; others work only when typed
    -- (codes handed out by a partner or support).
    is_public          boolean NOT NULL DEFAULT true,
    starts_at          timestamptz,
    ends_at            timestamptz,
    is_active          boolean NOT NULL DEFAULT true,
    created_by         uuid,
    created_at         timestamptz NOT NULL DEFAULT now(),
    updated_at         timestamptz NOT NULL DEFAULT now(),
    CHECK (funded_by = 'platform' OR restaurant_id IS NOT NULL),
    CHECK (kind <> 'free_delivery' OR funded_by = 'platform'),
    CHECK (starts_at IS NULL OR ends_at IS NULL OR starts_at < ends_at)
);
-- The cart's "offers for you" list reads active coupons for all or one restaurant.
CREATE INDEX coupons_active ON orders.coupons (restaurant_id) WHERE is_active;

-- One row per order that used a coupon. Cancelled and rejected orders don't
-- count toward the limits (the query joins the order's status).
CREATE TABLE orders.coupon_redemptions (
    order_id       uuid PRIMARY KEY REFERENCES orders.orders (id) ON DELETE CASCADE,
    coupon_id      uuid NOT NULL REFERENCES orders.coupons (id),
    customer_id    uuid NOT NULL,
    discount_paise bigint NOT NULL CHECK (discount_paise >= 0),
    created_at     timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX coupon_redemptions_by_customer ON orders.coupon_redemptions (customer_id, coupon_id);
CREATE INDEX coupon_redemptions_by_coupon ON orders.coupon_redemptions (coupon_id);
