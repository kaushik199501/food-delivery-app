-- name: InsertOrder :one
INSERT INTO orders.orders (
    code, customer_id, restaurant_id, restaurant_name, restaurant_lat, restaurant_lng,
    items_total_paise, delivery_fee_paise, platform_fee_paise, tax_paise, tip_paise, discount_paise, total_paise,
    payment_method, delivery_address, delivery_lat, delivery_lng, delivery_note, distance_m,
    delivery_otp, pickup_otp, idempotency_key
) VALUES (
    @code, @customer_id, @restaurant_id, @restaurant_name, @restaurant_lat, @restaurant_lng,
    @items_total_paise, @delivery_fee_paise, @platform_fee_paise, @tax_paise, @tip_paise, @discount_paise, @total_paise,
    @payment_method, @delivery_address, @delivery_lat, @delivery_lng, @delivery_note, @distance_m,
    @delivery_otp, @pickup_otp, @idempotency_key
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
WHERE restaurant_id = @restaurant_id AND placed_at >= @since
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
