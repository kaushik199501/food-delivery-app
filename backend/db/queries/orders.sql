-- name: InsertOrder :one
INSERT INTO orders.orders (
    code, customer_id, restaurant_id, restaurant_name, restaurant_lat, restaurant_lng, status, payment_expires_at,
    items_total_paise, delivery_fee_paise, platform_fee_paise, tax_paise, tip_paise, discount_paise, total_paise,
    small_cart_fee_paise, surge_fee_paise, surge_reason, food_tax_paise, restaurant_discount_paise, coupon_code,
    payment_method, delivery_address, delivery_lat, delivery_lng, delivery_note, distance_m,
    delivery_otp, pickup_otp, idempotency_key, eta_minutes, travel_minutes
) VALUES (
    @code, @customer_id, @restaurant_id, @restaurant_name, @restaurant_lat, @restaurant_lng, @status, @payment_expires_at,
    @items_total_paise, @delivery_fee_paise, @platform_fee_paise, @tax_paise, @tip_paise, @discount_paise, @total_paise,
    @small_cart_fee_paise, @surge_fee_paise, @surge_reason, @food_tax_paise, @restaurant_discount_paise, @coupon_code,
    @payment_method, @delivery_address, @delivery_lat, @delivery_lng, @delivery_note, @distance_m,
    @delivery_otp, @pickup_otp, @idempotency_key, @eta_minutes, @travel_minutes
)
ON CONFLICT (customer_id, idempotency_key) DO NOTHING
RETURNING id;

-- name: GetOrderIDByIdempotencyKey :one
SELECT id FROM orders.orders WHERE customer_id = @customer_id AND idempotency_key = @idempotency_key;

-- name: InsertOrderItems :copyfrom
INSERT INTO orders.order_items (order_id, line_no, item_id, name, unit_price_paise, quantity, is_veg, options, variant_id, addon_ids)
VALUES (@order_id, @line_no, @item_id, @name, @unit_price_paise, @quantity, @is_veg, @options, @variant_id, @addon_ids);

-- name: GetOrder :one
SELECT * FROM orders.orders WHERE id = @id;

-- name: GetOrderForUpdate :one
SELECT * FROM orders.orders WHERE id = @id FOR UPDATE;

-- name: ListItemsForOrders :many
-- Items for a page of orders in one query (no per-order lookups).
SELECT * FROM orders.order_items WHERE order_id = ANY(@order_ids::uuid[]) ORDER BY order_id, line_no;

-- name: ListCustomerOrders :many
SELECT * FROM orders.orders
WHERE customer_id = @customer_id
  AND (sqlc.narg('before')::timestamptz IS NULL OR placed_at < sqlc.narg('before'))
ORDER BY placed_at DESC
LIMIT @max_results;

-- name: ListRestaurantOpenOrders :many
SELECT * FROM orders.orders
WHERE restaurant_id = @restaurant_id AND status IN ('placed', 'accepted', 'ready')
ORDER BY placed_at;

-- name: ListRestaurantOrdersSince :many
SELECT * FROM orders.orders
WHERE restaurant_id = @restaurant_id AND placed_at >= @since AND status <> 'awaiting_payment'
ORDER BY placed_at DESC
LIMIT @max_results;

-- name: ListRiderOpenOrders :many
SELECT * FROM orders.orders
WHERE rider_id = @rider_id AND status IN ('accepted', 'ready', 'picked_up')
ORDER BY placed_at;

-- name: ListStatusEvents :many
SELECT * FROM orders.status_events WHERE order_id = @order_id ORDER BY id;

-- name: UpdateOrderStatus :exec
UPDATE orders.orders SET
    status = @status,
    prep_time_minutes = coalesce(sqlc.narg('prep_time_minutes'), prep_time_minutes),
    cancel_reason = coalesce(sqlc.narg('cancel_reason'), cancel_reason),
    payment_status = coalesce(sqlc.narg('payment_status'), payment_status),
    refund_to = coalesce(sqlc.narg('refund_to'), refund_to),
    fault = coalesce(sqlc.narg('fault'), fault),
    refund_paise = coalesce(sqlc.narg('refund_paise'), refund_paise),
    restaurant_compensated = coalesce(sqlc.narg('restaurant_compensated'), restaurant_compensated),
    restaurant_penalty_paise = coalesce(sqlc.narg('restaurant_penalty_paise'), restaurant_penalty_paise),
    payment_expires_at = CASE WHEN @status = 'awaiting_payment' THEN payment_expires_at END,
    -- A paid order reaches the restaurant now, so its clock starts now.
    placed_at = CASE WHEN status = 'awaiting_payment' AND @status = 'placed' THEN now() ELSE placed_at END,
    accepted_at = CASE WHEN @status = 'accepted' THEN now() ELSE accepted_at END,
    ready_at = CASE WHEN @status = 'ready' THEN now() ELSE ready_at END,
    picked_up_at = CASE WHEN @status = 'picked_up' THEN now() ELSE picked_up_at END,
    delivered_at = CASE WHEN @status = 'delivered' THEN now() ELSE delivered_at END,
    closed_at = CASE WHEN @status IN ('rejected', 'cancelled') THEN now() ELSE closed_at END,
    updated_at = now()
WHERE id = @id;

-- name: AssignRider :exec
UPDATE orders.orders SET rider_id = @rider_id, updated_at = now() WHERE id = @id;

-- name: InsertStatusEvent :exec
INSERT INTO orders.status_events (order_id, from_status, to_status, actor_role, actor_id, note)
VALUES (@order_id, sqlc.narg('from_status'), @to_status, @actor_role, sqlc.narg('actor_id'), @note);

-- name: InsertOutbox :exec
INSERT INTO orders.outbox (topic, key, payload) VALUES (@topic, @key, @payload);

-- name: ClaimOutbox :many
-- Locks a batch so several publishers never send the same row.
SELECT id, topic, key, payload FROM orders.outbox
WHERE published_at IS NULL
ORDER BY id
LIMIT @max_rows
FOR UPDATE SKIP LOCKED;

-- name: MarkOutboxPublished :exec
UPDATE orders.outbox SET published_at = now() WHERE id = ANY(@ids::bigint[]);

-- name: AdminListOrders :many
-- Newest first, filtered by any of status, restaurant or exact order code.
-- Asks for one row more than a page to tell whether there is a next page.
SELECT * FROM orders.orders
WHERE (sqlc.narg('status')::text IS NULL OR status = sqlc.narg('status'))
  AND (sqlc.narg('restaurant_id')::uuid IS NULL OR restaurant_id = sqlc.narg('restaurant_id'))
  AND (sqlc.narg('code')::text IS NULL OR code = sqlc.narg('code'))
ORDER BY placed_at DESC
LIMIT @max_results OFFSET @skip;

-- name: GetSetting :one
SELECT value FROM orders.settings WHERE key = @key;

-- name: PutSetting :exec
INSERT INTO orders.settings (key, value, updated_by, updated_at)
VALUES (@key, @value, @updated_by, now())
ON CONFLICT (key) DO UPDATE SET value = EXCLUDED.value, updated_by = EXCLUDED.updated_by, updated_at = now();

-- ---------- coupons (#21) ----------

-- name: GetCouponByCode :one
SELECT * FROM orders.coupons WHERE code = @code;

-- name: LockCoupon :one
SELECT * FROM orders.coupons WHERE id = @id FOR UPDATE;

-- name: ListOfferableCoupons :many
-- Active coupons a cart at this restaurant could use, best known first.
SELECT * FROM orders.coupons
WHERE is_active AND is_public
  AND (restaurant_id IS NULL OR restaurant_id = @restaurant_id)
  AND (starts_at IS NULL OR starts_at <= now())
  AND (ends_at IS NULL OR ends_at > now())
ORDER BY restaurant_id NULLS LAST, created_at DESC
LIMIT 50;

-- name: ListLiveCoupons :many
-- Every live coupon, for the public offers list (restaurant badges).
SELECT * FROM orders.coupons
WHERE is_active AND is_public
  AND (starts_at IS NULL OR starts_at <= now())
  AND (ends_at IS NULL OR ends_at > now())
ORDER BY created_at DESC
LIMIT 500;

-- name: CouponUses :many
-- Live uses (cancelled and rejected orders don't count) of the given coupons,
-- in total and by this customer. One query for the whole offers list.
SELECT r.coupon_id,
       count(*)::int AS total,
       (count(*) FILTER (WHERE r.customer_id = @customer_id))::int AS mine
FROM orders.coupon_redemptions r
JOIN orders.orders o ON o.id = r.order_id
WHERE r.coupon_id = ANY(@coupon_ids::uuid[])
  AND o.status NOT IN ('cancelled', 'rejected')
GROUP BY r.coupon_id;

-- name: CountLiveOrders :one
-- Orders that weren't cancelled or rejected: 0 means a first order.
SELECT count(*)::int FROM orders.orders
WHERE customer_id = @customer_id AND status NOT IN ('cancelled', 'rejected');

-- name: InsertRedemption :exec
INSERT INTO orders.coupon_redemptions (order_id, coupon_id, customer_id, discount_paise)
VALUES (@order_id, @coupon_id, @customer_id, @discount_paise);

-- name: ListCoupons :many
-- Admin list with use counts, newest first.
SELECT c.*,
       (SELECT count(*) FROM orders.coupon_redemptions r JOIN orders.orders o ON o.id = r.order_id
        WHERE r.coupon_id = c.id AND o.status NOT IN ('cancelled', 'rejected'))::int AS uses,
       (SELECT coalesce(sum(r.discount_paise), 0) FROM orders.coupon_redemptions r JOIN orders.orders o ON o.id = r.order_id
        WHERE r.coupon_id = c.id AND o.status NOT IN ('cancelled', 'rejected'))::bigint AS discount_given_paise
FROM orders.coupons c
ORDER BY c.created_at DESC
LIMIT 500;

-- name: CreateCoupon :one
INSERT INTO orders.coupons (
    code, title, description, kind, value, max_discount_paise, min_order_paise, funded_by, restaurant_id,
    per_user_limit, total_limit, first_order_only, is_public, starts_at, ends_at, is_active, created_by
) VALUES (
    @code, @title, @description, @kind, @value, @max_discount_paise, @min_order_paise, @funded_by, @restaurant_id,
    @per_user_limit, @total_limit, @first_order_only, @is_public, @starts_at, @ends_at, @is_active, @created_by
)
RETURNING *;

-- name: UpdateCoupon :one
-- The code can't change once made: people may have it saved or printed.
UPDATE orders.coupons SET
    title = @title, description = @description, kind = @kind, value = @value,
    max_discount_paise = @max_discount_paise, min_order_paise = @min_order_paise,
    funded_by = @funded_by, restaurant_id = @restaurant_id, per_user_limit = @per_user_limit,
    total_limit = @total_limit, first_order_only = @first_order_only, is_public = @is_public,
    starts_at = @starts_at, ends_at = @ends_at, is_active = @is_active, updated_at = now()
WHERE id = @id
RETURNING *;

-- ---------- payments (#22) ----------

-- name: SwitchToCash :exec
UPDATE orders.orders SET payment_method = 'cod', status = 'placed', payment_expires_at = NULL, placed_at = now(), updated_at = now()
WHERE id = @id AND status = 'awaiting_payment';

-- name: ListPaymentExpired :many
SELECT id FROM orders.orders
WHERE status = 'awaiting_payment' AND payment_expires_at < now()
ORDER BY payment_expires_at
LIMIT 50;

-- ---------- safeguards (#23) ----------

-- name: CustomerRefundsSince :one
-- Refunds a customer has had since a time (monthly limits). Uses orders_customer_refunds.
SELECT count(*)::int AS n, coalesce(sum(refund_paise), 0)::bigint AS paise
FROM orders.orders
WHERE customer_id = @customer_id AND refund_paise > 0 AND closed_at >= @since;
