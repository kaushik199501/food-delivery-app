DROP TABLE IF EXISTS orders.coupon_redemptions;
DROP TABLE IF EXISTS orders.coupons;
ALTER TABLE orders.orders
    DROP CONSTRAINT IF EXISTS restaurant_discount_within,
    DROP COLUMN IF EXISTS small_cart_fee_paise,
    DROP COLUMN IF EXISTS surge_fee_paise,
    DROP COLUMN IF EXISTS surge_reason,
    DROP COLUMN IF EXISTS food_tax_paise,
    DROP COLUMN IF EXISTS restaurant_discount_paise,
    DROP COLUMN IF EXISTS coupon_code;
