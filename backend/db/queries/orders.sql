-- name: InsertOrder :one
INSERT INTO orders.orders (
    code, customer_id, restaurant_id, restaurant_name, restaurant_lat, restaurant_lng, status, payment_expires_at,
    items_total_paise, delivery_fee_paise, platform_fee_paise, tax_paise, tip_paise, discount_paise, total_paise,
    small_cart_fee_paise, surge_fee_paise, surge_reason, food_tax_paise, restaurant_discount_paise, coupon_code,
    payment_method, delivery_address, delivery_lat, delivery_lng, delivery_note, distance_m,
    delivery_otp, pickup_otp, idempotency_key, eta_minutes, travel_minutes,
    fulfilment, scheduled_for, release_at, receiver_name, receiver_phone, gift_message, hide_bill, track_token,
    membership_id, member_saving_paise, delivery_discount_paise, party_id, zone_id
) VALUES (
    @code, @customer_id, @restaurant_id, @restaurant_name, @restaurant_lat, @restaurant_lng, @status, @payment_expires_at,
    @items_total_paise, @delivery_fee_paise, @platform_fee_paise, @tax_paise, @tip_paise, @discount_paise, @total_paise,
    @small_cart_fee_paise, @surge_fee_paise, @surge_reason, @food_tax_paise, @restaurant_discount_paise, @coupon_code,
    @payment_method, @delivery_address, @delivery_lat, @delivery_lng, @delivery_note, @distance_m,
    @delivery_otp, @pickup_otp, @idempotency_key, @eta_minutes, @travel_minutes,
    @fulfilment, @scheduled_for, @release_at, @receiver_name, @receiver_phone, @gift_message, @hide_bill, @track_token,
    @membership_id, @member_saving_paise, @delivery_discount_paise, sqlc.narg('party_id'), sqlc.narg('zone_id')
)
ON CONFLICT (customer_id, idempotency_key) DO NOTHING
RETURNING id;

-- name: GetOrderIDByIdempotencyKey :one
SELECT id FROM orders.orders WHERE customer_id = @customer_id AND idempotency_key = @idempotency_key;

-- name: InsertOrderItems :copyfrom
INSERT INTO orders.order_items (order_id, line_no, item_id, name, unit_price_paise, quantity, is_veg, options, variant_id, addon_ids, member_id, for_name)
VALUES (@order_id, @line_no, @item_id, @name, @unit_price_paise, @quantity, @is_veg, @options, @variant_id, @addon_ids, @member_id, @for_name);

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
WHERE restaurant_id = @restaurant_id AND placed_at >= @since AND status NOT IN ('awaiting_payment', 'scheduled')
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
    -- A paid or scheduled order reaches the restaurant now, so its clock starts now.
    placed_at = CASE WHEN status IN ('awaiting_payment', 'scheduled') AND @status = 'placed' THEN now() ELSE placed_at END,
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
-- in total, by this customer and by others on the same phone (#53). One query for the whole offers list.
SELECT r.coupon_id,
       count(*)::int AS total,
       (count(*) FILTER (WHERE r.customer_id = @customer_id))::int AS mine,
       (count(*) FILTER (WHERE r.customer_id IN (
           SELECT d.customer_id FROM orders.devices d WHERE d.device_id = @device_id AND d.customer_id <> @customer_id)))::int AS phone
FROM orders.coupon_redemptions r
JOIN orders.orders o ON o.id = r.order_id
WHERE r.coupon_id = ANY(@coupon_ids::uuid[])
  AND o.status NOT IN ('cancelled', 'rejected')
GROUP BY r.coupon_id;

-- name: BuyerFacts :one
-- What decides which coupons a customer can use: their orders that were not
-- cancelled or rejected (0 means a first order), those of other accounts on
-- the same phone, and whether fraud checks limited them (#53).
SELECT m.everywhere, m.here, p.everywhere AS phone_everywhere, p.here AS phone_here,
       coalesce((SELECT a.state FROM orders.risk_accounts a WHERE a.customer_id = @customer_id), '')::text AS state
FROM (SELECT count(*)::int AS everywhere, (count(*) FILTER (WHERE o.restaurant_id = @restaurant_id))::int AS here
      FROM orders.orders o WHERE o.customer_id = @customer_id AND o.status NOT IN ('cancelled', 'rejected')) m,
     (SELECT count(*)::int AS everywhere, (count(*) FILTER (WHERE o.restaurant_id = @restaurant_id))::int AS here
      FROM orders.devices d JOIN orders.orders o ON o.customer_id = d.customer_id
      WHERE d.device_id = @device_id AND d.customer_id <> @customer_id AND o.status NOT IN ('cancelled', 'rejected')) p;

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
    starts_at = @starts_at, ends_at = @ends_at,
    stopped = CASE WHEN @is_active THEN false WHEN is_active THEN true ELSE stopped END,
    is_active = @is_active, updated_at = now()
WHERE id = @id
RETURNING *;

-- name: LockRestaurantOffers :exec
-- One change at a time per restaurant, so the limit on live offers holds.
SELECT pg_advisory_xact_lock(hashtextextended('offers:' || CAST(@restaurant_id::uuid AS text), 0));

-- name: CountLiveRestaurantOffers :one
SELECT count(*)::int FROM orders.coupons
WHERE restaurant_id = @restaurant_id AND self_serve AND is_active AND (ends_at IS NULL OR ends_at > now()) AND id <> @except_id;

-- name: ListRestaurantOffers :many
-- One outlet's coupons with what each brought in, newest first. A new
-- customer is somebody whose first delivered order here used the coupon.
SELECT sqlc.embed(c), u.uses, u.delivered, u.discount_paise, u.sales_paise, u.new_customers
FROM orders.coupons c
CROSS JOIN LATERAL (
    SELECT (count(*) FILTER (WHERE o.status NOT IN ('cancelled', 'rejected')))::int AS uses,
           (count(*) FILTER (WHERE o.status = 'delivered'))::int AS delivered,
           coalesce(sum(o.restaurant_discount_paise) FILTER (WHERE o.status = 'delivered'), 0)::bigint AS discount_paise,
           coalesce(sum(o.items_total_paise - o.restaurant_discount_paise) FILTER (WHERE o.status = 'delivered'), 0)::bigint AS sales_paise,
           (count(*) FILTER (WHERE o.status = 'delivered' AND NOT EXISTS (
               SELECT 1 FROM orders.orders p
               WHERE p.customer_id = o.customer_id AND p.restaurant_id = o.restaurant_id AND p.status = 'delivered' AND p.placed_at < o.placed_at)))::int AS new_customers
    FROM orders.coupon_redemptions r JOIN orders.orders o ON o.id = r.order_id
    WHERE r.coupon_id = c.id
) u
WHERE c.restaurant_id = @restaurant_id::uuid
ORDER BY c.created_at DESC
LIMIT 100;

-- name: CreateRestaurantOffer :one
INSERT INTO orders.coupons (
    code, title, description, kind, value, max_discount_paise, min_order_paise, funded_by, restaurant_id,
    per_user_limit, total_limit, new_here_only, starts_at, ends_at, created_by, self_serve
) VALUES (
    @code, @title, @description, @kind, @value, @max_discount_paise, @min_order_paise, 'restaurant', @restaurant_id,
    @per_user_limit, @total_limit, @new_here_only, @starts_at, @ends_at, @created_by, true
)
RETURNING *;

-- name: ChangeRestaurantOffer :one
UPDATE orders.coupons SET
    is_active = @is_active, ends_at = @ends_at, total_limit = @total_limit, updated_at = now()
WHERE id = @id
RETURNING *;

-- ---------- payments (#22) ----------

-- name: SwitchToCash :exec
UPDATE orders.orders SET payment_method = 'cod', status = @status, payment_expires_at = NULL, placed_at = now(), updated_at = now()
WHERE id = @id AND status = 'awaiting_payment';

-- name: ListPaymentExpired :many
SELECT id FROM orders.orders
WHERE status = 'awaiting_payment' AND payment_expires_at < now()
ORDER BY payment_expires_at
LIMIT 50;

-- ---------- scheduled, pickup and gift orders (#35-#37) ----------

-- name: ListDueScheduled :many
-- Scheduled orders whose kitchen should hear about them now (orders_release).
SELECT id FROM orders.orders
WHERE status = 'scheduled' AND release_at <= now()
ORDER BY release_at
LIMIT 100;

-- name: Reschedule :exec
UPDATE orders.orders SET scheduled_for = @scheduled_for, release_at = @release_at, updated_at = now() WHERE id = @id;

-- name: GetOrderByTrackToken :one
SELECT * FROM orders.orders WHERE track_token = @track_token;

-- ---------- safeguards (#23) ----------

-- name: CustomerRefundsSince :one
-- Refunds a customer has had since a time (monthly limits): cancelled orders
-- and complaints. Uses orders_customer_refunds and tickets_customer_refunds.
SELECT count(*)::int AS n, coalesce(sum(paise), 0)::bigint AS paise FROM (
    SELECT o.refund_paise AS paise FROM orders.orders o
    WHERE o.customer_id = @customer_id AND o.refund_paise > 0 AND o.closed_at >= @since
    UNION ALL
    SELECT t.refund_paise FROM orders.tickets t
    WHERE t.customer_id = @customer_id AND t.refund_paise > 0 AND t.resolved_at >= @since
) r;

-- ---------- support tickets (#27) ----------

-- name: CreateTicket :one
INSERT INTO orders.tickets (order_id, order_code, customer_id, restaurant_id, rider_id, issue, items, claimed_paise, note, photos, escalated_reason)
VALUES (@order_id, @order_code, @customer_id, @restaurant_id, @rider_id, @issue, @items, @claimed_paise, @note, @photos, @escalated_reason)
ON CONFLICT (order_id) DO NOTHING
RETURNING *;

-- name: GetTicket :one
SELECT * FROM orders.tickets WHERE id = @id;

-- name: GetTicketForOrder :one
SELECT * FROM orders.tickets WHERE order_id = @order_id;

-- name: LockTicket :one
SELECT * FROM orders.tickets WHERE id = @id FOR UPDATE;

-- name: ResolveTicket :one
UPDATE orders.tickets
SET status = @status, auto = @auto, refund_paise = @refund_paise, refund_to = @refund_to, fault = @fault,
    restaurant_charge_paise = @restaurant_charge_paise, restaurant_status = @restaurant_status,
    resolution_note = @resolution_note, agent_id = @agent_id, resolved_at = now(), updated_at = now()
WHERE id = @id AND status = 'open'
RETURNING *;

-- name: SetTicketRestaurantStatus :one
-- Moves the restaurant's side on: pending -> accepted/disputed (restaurant),
-- disputed -> upheld/waived (support).
UPDATE orders.tickets
SET restaurant_status = @to_status,
    restaurant_note = CASE WHEN @note::text <> '' THEN @note ELSE restaurant_note END,
    updated_at = now()
WHERE id = @id AND restaurant_status = @from_status
RETURNING *;

-- name: OpenTickets :many
-- The support queue, oldest first. Uses tickets_queue.
SELECT * FROM orders.tickets WHERE status = 'open' ORDER BY created_at LIMIT @max_rows OFFSET @skip;

-- name: DisputedTickets :many
-- Restaurants that disagree with a charge. Uses tickets_disputed.
SELECT * FROM orders.tickets WHERE restaurant_status = 'disputed' ORDER BY updated_at LIMIT @max_rows OFFSET @skip;

-- name: RecentTickets :many
-- Everything, newest first. Uses tickets_recent.
SELECT * FROM orders.tickets ORDER BY created_at DESC LIMIT @max_rows OFFSET @skip;

-- name: RestaurantTickets :many
-- Complaints about one restaurant's orders, newest first. Uses tickets_restaurant.
SELECT * FROM orders.tickets WHERE restaurant_id = @restaurant_id ORDER BY created_at DESC LIMIT @max_rows OFFSET @skip;

-- name: CountPendingRestaurantTickets :one
SELECT count(*)::int FROM orders.tickets WHERE restaurant_id = @restaurant_id AND restaurant_status = 'pending';

-- ---------- ratings and tips (#28) ----------

-- name: GetRating :one
SELECT * FROM orders.ratings WHERE order_id = @order_id;

-- name: UpsertRating :one
INSERT INTO orders.ratings (order_id, order_code, customer_id, restaurant_id, rider_id, food_stars, delivery_stars,
                            food_tags, delivery_tags, review, review_status, flag_reason)
VALUES (@order_id, @order_code, @customer_id, @restaurant_id, @rider_id, @food_stars, @delivery_stars,
        @food_tags, @delivery_tags, @review, @review_status, @flag_reason)
ON CONFLICT (order_id) DO UPDATE
SET food_stars = EXCLUDED.food_stars, delivery_stars = EXCLUDED.delivery_stars, food_tags = EXCLUDED.food_tags,
    delivery_tags = EXCLUDED.delivery_tags, review = EXCLUDED.review, review_status = EXCLUDED.review_status,
    flag_reason = EXCLUDED.flag_reason, updated_at = now()
RETURNING *;

-- name: LockRestaurantRatings :exec
-- Serialises aggregate updates for one restaurant (two ratings at once).
SELECT pg_advisory_xact_lock(hashtextextended(@restaurant_id::text, 28));

-- name: RestaurantRatingSummary :one
SELECT coalesce(round(avg(food_stars), 1), 0)::float8 AS rating, count(*)::int AS rating_count,
       count(*) FILTER (WHERE food_stars = 5)::int AS five,
       count(*) FILTER (WHERE food_stars = 4)::int AS four,
       count(*) FILTER (WHERE food_stars = 3)::int AS three,
       count(*) FILTER (WHERE food_stars = 2)::int AS two,
       count(*) FILTER (WHERE food_stars = 1)::int AS one
FROM orders.ratings WHERE restaurant_id = @restaurant_id;

-- name: PublishedReviews :many
SELECT * FROM orders.ratings
WHERE restaurant_id = @restaurant_id AND review_status = 'published'
ORDER BY created_at DESC LIMIT @max_rows OFFSET @skip;

-- name: RestaurantRatings :many
-- Everything for the restaurant's own page except reviews a moderator hid.
SELECT * FROM orders.ratings
WHERE restaurant_id = @restaurant_id
ORDER BY created_at DESC LIMIT @max_rows OFFSET @skip;

-- name: SetRatingReply :one
UPDATE orders.ratings SET reply = @reply, reply_at = now(), updated_at = now()
WHERE order_id = @order_id AND review_status IN ('published', 'pending')
RETURNING *;

-- name: PendingReviews :many
SELECT * FROM orders.ratings WHERE review_status = 'pending' ORDER BY created_at LIMIT @max_rows OFFSET @skip;

-- name: HiddenReviews :many
SELECT * FROM orders.ratings WHERE review_status = 'hidden' ORDER BY moderated_at DESC LIMIT @max_rows OFFSET @skip;

-- name: ModerateReview :one
UPDATE orders.ratings SET review_status = @review_status, moderated_by = @moderated_by, moderated_at = now(), updated_at = now()
WHERE order_id = @order_id AND review_status <> 'none'
RETURNING *;

-- name: RiderRatingSummary :one
-- The rider's average over their last 100 rated trips.
SELECT coalesce(round(avg(delivery_stars), 1), 0)::float8 AS rating, count(*)::int AS rating_count
FROM (SELECT delivery_stars FROM orders.ratings
      WHERE rider_id = @rider_id AND delivery_stars IS NOT NULL
      ORDER BY created_at DESC LIMIT 100) recent;

-- name: GetTip :one
SELECT * FROM orders.tips WHERE order_id = @order_id;

-- name: LockTip :one
SELECT * FROM orders.tips WHERE order_id = @order_id FOR UPDATE;

-- name: UpsertPendingTip :one
-- A new tip, or a changed amount or method for one not yet paid.
INSERT INTO orders.tips (order_id, order_code, customer_id, rider_id, amount_paise, method)
VALUES (@order_id, @order_code, @customer_id, @rider_id, @amount_paise, @method)
ON CONFLICT (order_id) DO UPDATE SET amount_paise = EXCLUDED.amount_paise, method = EXCLUDED.method
WHERE orders.tips.status = 'pending'
RETURNING *;

-- name: MarkTipPaid :one
UPDATE orders.tips SET status = 'paid', method = @method, paid_at = now()
WHERE order_id = @order_id AND status = 'pending'
RETURNING *;

-- name: RiderTipsSince :one
SELECT coalesce(sum(amount_paise), 0)::bigint AS paise, count(*)::int AS tips
FROM orders.tips WHERE rider_id = @rider_id AND status = 'paid' AND paid_at >= @since;

-- Restaurant operations (#29)

-- name: ListAcceptExpired :many
SELECT id FROM orders.orders
WHERE status = 'placed' AND placed_at < @before
ORDER BY placed_at LIMIT 100;

-- name: CountMissedSince :one
-- Only orders rejected soon after the kitchen's time ran out count: a backlog
-- swept after the orders service was down isn't the kitchen's fault.
SELECT count(*)::int FROM orders.orders
WHERE restaurant_id = @restaurant_id AND status = 'rejected' AND cancel_reason = 'no_response'
  AND placed_at >= @since AND closed_at <= placed_at + make_interval(secs => @max_wait_seconds::float8);

-- name: InsertRestaurantAlert :one
INSERT INTO orders.restaurant_alerts (restaurant_id, restaurant_name, kind, misses)
VALUES (@restaurant_id, @restaurant_name, @kind, @misses)
RETURNING *;

-- name: LatestRestaurantAlert :one
SELECT * FROM orders.restaurant_alerts
WHERE restaurant_id = @restaurant_id ORDER BY created_at DESC LIMIT 1;

-- name: OpenRestaurantAlerts :many
SELECT * FROM orders.restaurant_alerts WHERE resolved_at IS NULL
ORDER BY created_at DESC LIMIT 200;

-- name: ResolveRestaurantAlert :execrows
UPDATE orders.restaurant_alerts SET resolved_at = now(), resolved_by = @resolved_by
WHERE id = @id AND resolved_at IS NULL;

-- name: SalesByDay :many
-- One row per Kolkata day with any orders between from and to.
SELECT (date_trunc('day', placed_at AT TIME ZONE 'Asia/Kolkata'))::date AS day,
       count(*) FILTER (WHERE status = 'delivered')::int AS delivered,
       count(*) FILTER (WHERE status = 'rejected')::int AS rejected,
       count(*) FILTER (WHERE status = 'cancelled')::int AS cancelled,
       coalesce(sum(items_total_paise - restaurant_discount_paise) FILTER (WHERE status = 'delivered'), 0)::bigint AS sales_paise
FROM orders.orders
WHERE restaurant_id = @restaurant_id AND placed_at >= @from_at AND placed_at < @to_at AND status NOT IN ('awaiting_payment', 'scheduled')
GROUP BY 1 ORDER BY 1;

-- name: SalesByOutlet :many
-- One row per outlet and Kolkata day, for owners and managers of several outlets.
SELECT restaurant_id, (date_trunc('day', placed_at AT TIME ZONE 'Asia/Kolkata'))::date AS day,
       count(*) FILTER (WHERE status = 'delivered')::int AS delivered,
       count(*) FILTER (WHERE status = 'rejected')::int AS rejected,
       count(*) FILTER (WHERE status = 'cancelled')::int AS cancelled,
       count(*) FILTER (WHERE status = 'rejected' AND cancel_reason = 'no_response')::int AS missed,
       coalesce(sum(items_total_paise - restaurant_discount_paise) FILTER (WHERE status = 'delivered'), 0)::bigint AS sales_paise
FROM orders.orders
WHERE restaurant_id = ANY(@restaurant_ids::uuid[]) AND placed_at >= @from_at AND placed_at < @to_at AND status NOT IN ('awaiting_payment', 'scheduled')
GROUP BY 1, 2;

-- name: SalesByHour :many
-- Delivered orders by Kolkata hour of day (0-23), for spotting the rush.
SELECT extract(hour FROM placed_at AT TIME ZONE 'Asia/Kolkata')::int AS hour,
       count(*)::int AS orders
FROM orders.orders
WHERE restaurant_id = @restaurant_id AND placed_at >= @from_at AND placed_at < @to_at AND status = 'delivered'
GROUP BY 1 ORDER BY 1;

-- name: SalesTopDishes :many
-- Grouped by the dish's name as ordered, so a dish re-created in the menu
-- editor still counts as one best seller.
SELECT (max(i.item_id::text))::uuid AS item_id, i.name, sum(i.quantity)::int AS quantity,
       sum(i.unit_price_paise * i.quantity)::bigint AS sales_paise
FROM orders.orders o JOIN orders.order_items i ON i.order_id = o.id
WHERE o.restaurant_id = @restaurant_id AND o.placed_at >= @from_at AND o.placed_at < @to_at AND o.status = 'delivered'
GROUP BY i.name ORDER BY 3 DESC, 4 DESC LIMIT 10;

-- name: SalesTimes :one
-- Average minutes to accept and to have the food ready, over delivered orders.
SELECT coalesce(avg(extract(epoch FROM accepted_at - placed_at)) / 60, 0)::float8 AS accept_minutes,
       coalesce(avg(extract(epoch FROM ready_at - accepted_at)) FILTER (WHERE ready_at IS NOT NULL) / 60, 0)::float8 AS prep_minutes,
       count(*) FILTER (WHERE status = 'rejected' AND cancel_reason = 'no_response')::int AS missed
FROM orders.orders
WHERE restaurant_id = @restaurant_id AND placed_at >= @from_at AND placed_at < @to_at AND status IN ('delivered', 'rejected');

-- name: LockRestaurantOps :exec
-- Serialises miss counting for one restaurant (two orders timing out at once).
SELECT pg_advisory_xact_lock(hashtextextended(@restaurant_id::text, 29));

-- ---------- Group orders (#38) ----------

-- name: CancelHostGroups :many
-- One shared cart per host at a time.
UPDATE orders.groups SET status = 'cancelled', version = version + 1
WHERE host_id = @host_id AND status IN ('open', 'locked') RETURNING *;

-- name: InsertGroup :one
INSERT INTO orders.groups (code, host_id, restaurant_id, restaurant_name, expires_at)
VALUES (@code, @host_id, @restaurant_id, @restaurant_name, @expires_at) RETURNING *;

-- name: GetGroup :one
SELECT * FROM orders.groups WHERE code = @code;

-- name: GetGroupForUpdate :one
SELECT * FROM orders.groups WHERE code = @code FOR UPDATE;

-- name: ListGroupMembers :many
SELECT * FROM orders.group_members WHERE group_id = @group_id ORDER BY joined_at, user_id;

-- name: UpsertGroupMember :exec
INSERT INTO orders.group_members (group_id, user_id, name) VALUES (@group_id, @user_id, @name)
ON CONFLICT (group_id, user_id) DO UPDATE SET name = excluded.name;

-- name: SetGroupLines :exec
UPDATE orders.group_members SET lines = @lines, done = false WHERE group_id = @group_id AND user_id = @user_id;

-- name: SetGroupDone :exec
UPDATE orders.group_members SET done = @done WHERE group_id = @group_id AND user_id = @user_id;

-- name: DeleteGroupMember :execrows
DELETE FROM orders.group_members WHERE group_id = @group_id AND user_id = @user_id;

-- name: SetGroupStatus :exec
UPDATE orders.groups SET status = @status, version = version + 1 WHERE id = @id;

-- name: TouchGroup :exec
UPDATE orders.groups SET version = version + 1 WHERE id = @id;

-- name: MarkGroupOrdered :execrows
-- Only the exact cart that was priced: any change since then stops the order.
UPDATE orders.groups SET status = 'ordered', order_id = @order_id, version = version + 1
WHERE id = @id AND host_id = @host_id AND status = 'locked' AND version = @version AND expires_at > now();

-- name: DeleteOldGroups :execrows
DELETE FROM orders.groups WHERE created_at < @before;

-- Membership (#40) -----------------------------------------------------------

-- name: ListMemberPlans :many
SELECT p.*,
       (SELECT count(DISTINCT m.customer_id) FROM orders.memberships m
        WHERE m.plan_id = p.id AND m.status = 'active' AND m.starts_at <= now() AND m.ends_at > now())::int AS members
FROM orders.member_plans p
ORDER BY p.is_active DESC, p.price_paise, p.created_at;

-- name: ListLivePlans :many
SELECT * FROM orders.member_plans WHERE is_active ORDER BY price_paise, created_at;

-- name: GetMemberPlan :one
SELECT * FROM orders.member_plans WHERE id = @id;

-- name: CreateMemberPlan :one
INSERT INTO orders.member_plans (name, price_paise, days, free_delivery, free_delivery_min_paise, discount_bps, discount_max_paise, discount_min_paise, refund_days, is_active, created_by)
VALUES (@name, @price_paise, @days, @free_delivery, @free_delivery_min_paise, @discount_bps, @discount_max_paise, @discount_min_paise, @refund_days, @is_active, @created_by)
RETURNING *;

-- name: UpdateMemberPlan :one
UPDATE orders.member_plans SET name = @name, price_paise = @price_paise, days = @days, free_delivery = @free_delivery,
    free_delivery_min_paise = @free_delivery_min_paise, discount_bps = @discount_bps, discount_max_paise = @discount_max_paise,
    discount_min_paise = @discount_min_paise, refund_days = @refund_days, is_active = @is_active, updated_at = now()
WHERE id = @id RETURNING *;

-- name: LockCustomer :exec
-- One purchase or cancellation at a time per customer (until the transaction ends).
SELECT pg_advisory_xact_lock(hashtextextended(CAST(@customer_id::uuid AS text), 40));

-- name: LivePeriods :many
-- The period running now and the one bought to follow it.
SELECT * FROM orders.memberships WHERE customer_id = @customer_id AND status = 'active' AND ends_at > now() ORDER BY starts_at;

-- name: CreateMembership :one
INSERT INTO orders.memberships (customer_id, plan_id, plan_name, price_paise, days, free_delivery, free_delivery_min_paise,
    discount_bps, discount_max_paise, discount_min_paise, refund_days, method, idempotency_key)
SELECT @customer_id, p.id, p.name, p.price_paise, p.days, p.free_delivery, p.free_delivery_min_paise,
    p.discount_bps, p.discount_max_paise, p.discount_min_paise, p.refund_days, @method, @idempotency_key
FROM orders.member_plans p WHERE p.id = @plan_id AND p.is_active
ON CONFLICT (customer_id, idempotency_key) DO NOTHING
RETURNING *;

-- name: MembershipByKey :one
SELECT * FROM orders.memberships WHERE customer_id = @customer_id AND idempotency_key = @idempotency_key;

-- name: GetMembership :one
SELECT * FROM orders.memberships WHERE id = @id;

-- name: LockMembership :one
SELECT * FROM orders.memberships WHERE id = @id FOR UPDATE;

-- name: MembershipStillLive :one
-- Holds off a cancellation while an order using the membership is placed.
SELECT id FROM orders.memberships WHERE id = @id AND status = 'active' AND ends_at > now() FOR SHARE;

-- name: ActivateMembership :one
UPDATE orders.memberships SET status = 'active', starts_at = @starts_at, ends_at = @ends_at, paid_at = now()
WHERE id = @id AND status = 'pending' RETURNING *;

-- name: CancelMembership :one
UPDATE orders.memberships SET status = 'cancelled', cancelled_at = now(), refund_to = @refund_to WHERE id = @id RETURNING *;

-- name: MembershipUse :many
-- What each period has saved, leaving out cancelled orders.
SELECT membership_id::uuid AS membership_id, count(*)::int AS orders, sum(member_saving_paise)::bigint AS saved_paise
FROM orders.orders
WHERE membership_id = ANY(@ids::uuid[]) AND status NOT IN ('cancelled', 'rejected')
GROUP BY membership_id;

-- name: ClaimEndingMemberships :many
-- Periods ending soon that nothing follows; each is reminded once.
UPDATE orders.memberships m SET reminded_at = now()
WHERE m.id IN (
    SELECT x.id FROM orders.memberships x
    WHERE x.status = 'active' AND x.reminded_at IS NULL AND x.ends_at > now() AND x.ends_at < now() + interval '3 days'
      AND NOT EXISTS (SELECT 1 FROM orders.memberships n WHERE n.customer_id = x.customer_id AND n.status = 'active' AND n.ends_at > x.ends_at)
    ORDER BY x.ends_at LIMIT 200 FOR UPDATE SKIP LOCKED)
RETURNING *;

-- Referrals (#41) ------------------------------------------------------------

-- name: GetReferralCode :one
SELECT code FROM orders.referral_codes WHERE customer_id = @customer_id;

-- name: CreateReferralCode :exec
-- A clash on the code is retried by the caller; on the customer it is a race both win.
INSERT INTO orders.referral_codes (customer_id, code) VALUES (@customer_id, @code) ON CONFLICT DO NOTHING;

-- name: ReferralCodeOwner :one
SELECT customer_id FROM orders.referral_codes WHERE code = @code;

-- name: HasOrdered :one
-- An order that went ahead, or still may.
SELECT EXISTS (SELECT 1 FROM orders.orders WHERE customer_id = @customer_id AND status NOT IN ('cancelled', 'rejected'))::boolean;

-- name: CreateReferral :one
INSERT INTO orders.referrals (friend_id, referrer_id, friend_paise, referrer_paise, min_order_paise, expires_at)
VALUES (@friend_id, @referrer_id, @friend_paise, @referrer_paise, @min_order_paise, @expires_at)
ON CONFLICT DO NOTHING
RETURNING *;

-- name: GetReferral :one
SELECT * FROM orders.referrals WHERE friend_id = @friend_id;

-- name: LockReferral :one
SELECT * FROM orders.referrals WHERE friend_id = @friend_id FOR UPDATE;

-- name: LockReferralByID :one
SELECT * FROM orders.referrals WHERE id = @id FOR UPDATE;

-- name: ListReferrals :many
SELECT * FROM orders.referrals WHERE referrer_id = @referrer_id ORDER BY created_at DESC LIMIT 50;

-- name: ReferralTotals :one
-- How many friends brought this customer a reward since a day, and what they earned in all.
SELECT count(*) FILTER (WHERE decided_at >= @since AND referrer_got_paise > 0)::int AS since_count,
       coalesce(sum(referrer_got_paise), 0)::bigint AS earned_paise
FROM orders.referrals WHERE referrer_id = @referrer_id AND status = 'rewarded';

-- name: SameHome :one
-- Did the referrer ever have food brought to this very door?
SELECT EXISTS (
    SELECT 1 FROM orders.orders o
    WHERE o.customer_id = @referrer_id AND o.fulfilment = 'delivery' AND o.status NOT IN ('cancelled', 'rejected')
      AND abs(o.delivery_lat - @lat::float8) < 0.0005 AND abs(o.delivery_lng - @lng::float8) < 0.0005
      AND lower(regexp_replace(o.delivery_address, '[^[:alnum:]]', '', 'g')) = lower(regexp_replace(@address::text, '[^[:alnum:]]', '', 'g'))
)::boolean;

-- name: DecideReferral :exec
UPDATE orders.referrals SET status = @status, refused_for = @refused_for, referrer_got_paise = @referrer_got_paise,
    order_id = coalesce(sqlc.narg(order_id), order_id), decided_at = now(), decided_by = sqlc.narg(decided_by)
WHERE friend_id = @friend_id;

-- name: ReferralStats :one
SELECT count(*)::int AS joined, count(*) FILTER (WHERE status = 'rewarded')::int AS rewarded,
       count(*) FILTER (WHERE status = 'refused')::int AS refused,
       coalesce(sum(friend_paise) FILTER (WHERE status = 'rewarded'), 0)::bigint AS friend_paise,
       coalesce(sum(referrer_got_paise), 0)::bigint AS referrer_paise
FROM orders.referrals WHERE created_at >= @since;

-- name: ListRefusedReferrals :many
SELECT r.*, o.code AS order_code FROM orders.referrals r LEFT JOIN orders.orders o ON o.id = r.order_id
WHERE r.status = 'refused' ORDER BY r.decided_at DESC LIMIT @lim OFFSET @off;

-- Gift cards (#42) -----------------------------------------------------------

-- name: CreateGiftCard :one
INSERT INTO orders.gift_cards (id, buyer_id, amount_paise, to_name, from_name, message, code_hash, idempotency_key)
VALUES (@id, @buyer_id, @amount_paise, @to_name, @from_name, @message, @code_hash, @idempotency_key)
RETURNING *;

-- name: GiftCardByKey :one
SELECT * FROM orders.gift_cards WHERE buyer_id = @buyer_id AND idempotency_key = @idempotency_key;

-- name: GetGiftCard :one
SELECT * FROM orders.gift_cards WHERE id = @id;

-- name: LockGiftCard :one
SELECT * FROM orders.gift_cards WHERE id = @id FOR UPDATE;

-- name: GiftCardByHash :one
SELECT * FROM orders.gift_cards WHERE code_hash = @code_hash AND status <> 'pending';

-- name: LockGiftCardByHash :one
SELECT * FROM orders.gift_cards WHERE code_hash = @code_hash AND status <> 'pending' FOR UPDATE;

-- name: GiftCardsBought :one
-- Rupees spent on gift cards since a time, for the daily limit.
SELECT coalesce(sum(amount_paise), 0)::bigint FROM orders.gift_cards
WHERE buyer_id = @buyer_id AND created_at >= @since AND paid_at >= @since AND status <> 'cancelled';

-- name: ListGiftCards :many
SELECT * FROM orders.gift_cards WHERE buyer_id = @buyer_id AND status <> 'pending' ORDER BY created_at DESC LIMIT 50;

-- name: ActivateGiftCard :one
UPDATE orders.gift_cards SET status = 'active', paid_at = now(), expires_at = @expires_at
WHERE id = @id AND status = 'pending' RETURNING *;

-- name: CloseGiftCard :one
UPDATE orders.gift_cards SET status = @status, redeemed_by = sqlc.narg(redeemed_by), closed_at = now()
WHERE id = @id AND status = 'active' RETURNING *;

-- name: ExpireGiftCards :many
UPDATE orders.gift_cards SET status = 'expired', closed_at = now()
WHERE id IN (SELECT x.id FROM orders.gift_cards x WHERE x.status = 'active' AND x.expires_at <= now()
             ORDER BY x.expires_at LIMIT 200 FOR UPDATE SKIP LOCKED)
RETURNING *;

-- name: ClaimEndingGiftCards :many
-- Unused cards with a month left; the buyer is reminded once.
UPDATE orders.gift_cards SET reminded_at = now()
WHERE id IN (SELECT x.id FROM orders.gift_cards x WHERE x.status = 'active' AND x.reminded_at IS NULL
             AND x.expires_at > now() AND x.expires_at < now() + interval '30 days'
             ORDER BY x.expires_at LIMIT 200 FOR UPDATE SKIP LOCKED)
RETURNING *;

-- name: AdminGiftCards :many
SELECT id, amount_paise, status, paid_at, expires_at, closed_at, buyer_id, redeemed_by FROM orders.gift_cards
WHERE status <> 'pending' AND (sqlc.narg(status)::text IS NULL OR status = sqlc.narg(status))
ORDER BY created_at DESC LIMIT @lim OFFSET @off;

-- name: GiftCardTotals :one
-- What unused cards still owe, and how many there are.
SELECT count(*)::int AS cards, coalesce(sum(amount_paise), 0)::bigint AS paise FROM orders.gift_cards WHERE status = 'active';

-- ---------- party orders (#43) ----------

-- name: GetPartySettings :one
SELECT * FROM orders.party_settings WHERE restaurant_id = @restaurant_id;

-- name: SavePartySettings :one
INSERT INTO orders.party_settings (restaurant_id, enabled, min_notice_hours, max_per_day, min_order_paise, delivers)
VALUES (@restaurant_id, @enabled, @min_notice_hours, @max_per_day, @min_order_paise, @delivers)
ON CONFLICT (restaurant_id) DO UPDATE SET enabled = excluded.enabled, min_notice_hours = excluded.min_notice_hours,
    max_per_day = excluded.max_per_day, min_order_paise = excluded.min_order_paise, delivers = excluded.delivers, updated_at = now()
RETURNING *;

-- name: CreateParty :one
INSERT INTO orders.parties (code, customer_id, restaurant_id, restaurant_name, restaurant_lat, restaurant_lng, event_at, guests,
    fulfilment, address, lat, lng, note, lines, reply_by, idempotency_key)
VALUES (@code, @customer_id, @restaurant_id, @restaurant_name, @restaurant_lat, @restaurant_lng, @event_at, @guests,
    @fulfilment, @address, @lat, @lng, @note, @lines, @reply_by, @idempotency_key)
ON CONFLICT (customer_id, idempotency_key) DO NOTHING
RETURNING *;

-- name: PartyByKey :one
SELECT * FROM orders.parties WHERE customer_id = @customer_id AND idempotency_key = @idempotency_key;

-- name: GetParty :one
SELECT * FROM orders.parties WHERE id = @id;

-- name: LockParty :one
SELECT * FROM orders.parties WHERE id = @id FOR UPDATE;

-- name: OpenPartyRequests :one
-- Requests a customer has waiting for an answer.
SELECT count(*)::int FROM orders.parties WHERE customer_id = @customer_id AND status IN ('requested', 'quoted');

-- name: CustomerParties :many
SELECT * FROM orders.parties WHERE customer_id = @customer_id ORDER BY created_at DESC LIMIT 50;

-- name: OpenRestaurantParties :many
SELECT * FROM orders.parties WHERE restaurant_id = @restaurant_id AND status IN ('requested', 'quoted', 'confirmed', 'paid')
ORDER BY event_at LIMIT 200;

-- name: PastRestaurantParties :many
SELECT * FROM orders.parties WHERE restaurant_id = @restaurant_id AND status IN ('started', 'declined', 'cancelled', 'expired')
ORDER BY event_at DESC LIMIT 50;

-- name: AdminParties :many
SELECT * FROM orders.parties WHERE sqlc.narg('status')::text IS NULL OR status = sqlc.narg('status')
ORDER BY created_at DESC LIMIT @lim OFFSET @off;

-- name: PartiesBooked :one
-- Parties holding a place between two times (one day) at a restaurant.
SELECT count(*)::int FROM orders.parties
WHERE restaurant_id = @restaurant_id AND event_at >= @day AND event_at < @next_day AND status IN ('confirmed', 'paid', 'started');

-- name: QuoteParty :one
UPDATE orders.parties SET status = 'quoted', quote_lines = @quote_lines, quote_note = @quote_note, bill = @bill, total_paise = @total_paise,
    deposit_paise = @deposit_paise, quoted_at = now(), quote_expires_at = @quote_expires_at, balance_due_at = @balance_due_at,
    free_cancel_until = @free_cancel_until
WHERE id = @id RETURNING *;

-- name: PartyChangeAsked :one
UPDATE orders.parties SET status = 'requested', note = @note, guests = @guests, reply_by = @reply_by WHERE id = @id RETURNING *;

-- name: PartyDepositPaid :one
UPDATE orders.parties SET status = CASE WHEN @paise::bigint = total_paise THEN 'paid' ELSE 'confirmed' END,
    deposit_method = @method, deposit_paid_paise = @paise, confirmed_at = now()
WHERE id = @id RETURNING *;

-- name: PartyBalancePaid :one
UPDATE orders.parties SET status = 'paid', balance_method = @method, balance_paid_paise = @paise WHERE id = @id RETURNING *;

-- name: CloseParty :one
UPDATE orders.parties SET status = @status, closed_by = @closed_by, close_reason = @close_reason, refund_paise = @refund_paise, closed_at = now()
WHERE id = @id RETURNING *;

-- name: StartParty :exec
UPDATE orders.parties SET status = 'started', order_id = @order_id WHERE id = @id;

-- name: ExpireParties :many
-- Requests nobody answered and quotes nobody took.
UPDATE orders.parties SET status = 'expired', closed_at = now()
WHERE id IN (SELECT p.id FROM orders.parties p
    WHERE (p.status = 'requested' AND p.reply_by <= now()) OR (p.status = 'quoted' AND p.quote_expires_at <= now())
    ORDER BY p.event_at LIMIT 200 FOR UPDATE SKIP LOCKED)
RETURNING *;

-- name: RemindPartyBalances :many
UPDATE orders.parties SET reminded_at = now()
WHERE id IN (SELECT p.id FROM orders.parties p
    WHERE p.status = 'confirmed' AND p.reminded_at IS NULL AND p.balance_due_at <= now() + interval '24 hours'
    ORDER BY p.event_at LIMIT 200 FOR UPDATE SKIP LOCKED)
RETURNING *;

-- name: DueParties :many
-- Confirmed parties whose balance is late, and paid ones the kitchen should start on.
SELECT id, status FROM orders.parties
WHERE (status = 'confirmed' AND balance_due_at <= now()) OR (status = 'paid' AND event_at <= @start_before)
ORDER BY event_at LIMIT 200;

-- ---------- Business insights (#47) ----------

-- name: InsightBuyers :many
-- People who ordered on each Kolkata day: one person counts once a day, like menu visits.
SELECT (date_trunc('day', placed_at AT TIME ZONE 'Asia/Kolkata'))::date AS day, count(DISTINCT customer_id)::int AS people
FROM orders.orders
WHERE restaurant_id = @restaurant_id AND placed_at >= @from_at AND placed_at < @to_at AND status NOT IN ('awaiting_payment', 'scheduled')
GROUP BY 1 ORDER BY 1;

-- name: InsightHours :many
-- Delivered orders by weekday (1 Monday to 7 Sunday) and hour, Kolkata.
SELECT extract(isodow FROM placed_at AT TIME ZONE 'Asia/Kolkata')::int AS weekday,
       extract(hour FROM placed_at AT TIME ZONE 'Asia/Kolkata')::int AS hour, count(*)::int AS orders
FROM orders.orders
WHERE restaurant_id = @restaurant_id AND placed_at >= @from_at AND placed_at < @to_at AND status = 'delivered'
GROUP BY 1, 2;

-- name: InsightDishes :many
-- Every dish sold, best first; by name, like the sales page.
SELECT i.name, sum(i.quantity)::int AS quantity, count(DISTINCT o.id)::int AS orders,
       sum(i.unit_price_paise * i.quantity)::bigint AS sales_paise
FROM orders.orders o JOIN orders.order_items i ON i.order_id = o.id
WHERE o.restaurant_id = @restaurant_id AND o.placed_at >= @from_at AND o.placed_at < @to_at AND o.status = 'delivered'
GROUP BY i.name ORDER BY 2 DESC, 4 DESC LIMIT 500;

-- name: InsightCustomers :one
-- New: the first delivered order ever at this outlet falls in the period.
SELECT count(*)::int AS total,
       count(*) FILTER (WHERE NOT EXISTS (
           SELECT 1 FROM orders.orders b
           WHERE b.restaurant_id = @restaurant_id AND b.customer_id = c.customer_id AND b.status = 'delivered' AND b.placed_at < @from_at))::int AS new_here,
       count(*) FILTER (WHERE c.n > 1)::int AS ordered_again,
       coalesce(sum(c.n), 0)::int AS orders,
       coalesce(sum(c.paise), 0)::bigint AS sales_paise
FROM (SELECT customer_id, count(*) AS n, sum(items_total_paise - restaurant_discount_paise) AS paise
      FROM orders.orders o
      WHERE o.restaurant_id = @restaurant_id AND o.placed_at >= @from_at AND o.placed_at < @to_at AND o.status = 'delivered'
      GROUP BY customer_id) c;

-- name: InsightOutlets :many
-- The figures compared between outlets, for those with enough orders to mean something.
SELECT o.restaurant_id,
       count(*) FILTER (WHERE o.status = 'delivered')::int AS delivered,
       coalesce(sum(o.items_total_paise - o.restaurant_discount_paise) FILTER (WHERE o.status = 'delivered'), 0)::bigint AS sales_paise,
       count(*) FILTER (WHERE o.status = 'rejected')::int AS rejected,
       coalesce(avg(extract(epoch FROM o.ready_at - o.accepted_at)) FILTER (WHERE o.status = 'delivered' AND o.ready_at IS NOT NULL) / 60, 0)::float8 AS prep_minutes,
       count(DISTINCT o.customer_id) FILTER (WHERE o.status = 'delivered')::int AS customers
FROM orders.orders o
WHERE o.restaurant_id = ANY(@restaurant_ids::uuid[]) AND o.placed_at >= @from_at AND o.placed_at < @to_at AND o.status IN ('delivered', 'rejected')
GROUP BY 1 HAVING count(*) FILTER (WHERE o.status = 'delivered') >= @min_orders::int;

-- ---------- POS integration (#48) ----------

-- name: LockPos :exec
SELECT pg_advisory_xact_lock(hashtextextended(@restaurant_id::text, 48));

-- name: InsertPosKey :one
INSERT INTO orders.pos_keys (restaurant_id, name, hint, hash, created_by)
VALUES (@restaurant_id, @name, @hint, @hash, @created_by) RETURNING *;

-- name: ListPosKeys :many
SELECT * FROM orders.pos_keys WHERE restaurant_id = @restaurant_id AND revoked_at IS NULL ORDER BY created_at;

-- name: RevokePosKey :execrows
UPDATE orders.pos_keys SET revoked_at = now() WHERE id = @id AND restaurant_id = @restaurant_id AND revoked_at IS NULL;

-- name: FindPosKey :one
SELECT * FROM orders.pos_keys WHERE hash = @hash AND revoked_at IS NULL;

-- name: TouchPosKey :exec
UPDATE orders.pos_keys SET last_used_at = now() WHERE id = @id;

-- name: GetPosWebhook :one
SELECT * FROM orders.pos_webhooks WHERE restaurant_id = @restaurant_id;

-- name: SavePosWebhook :one
INSERT INTO orders.pos_webhooks (restaurant_id, url) VALUES (@restaurant_id, @url)
ON CONFLICT (restaurant_id) DO UPDATE SET url = excluded.url, updated_at = now() RETURNING *;

-- name: NewPosSecret :execrows
UPDATE orders.pos_webhooks SET secret_version = secret_version + 1, updated_at = now() WHERE restaurant_id = @restaurant_id;

-- name: DeletePosWebhook :exec
DELETE FROM orders.pos_webhooks WHERE restaurant_id = @restaurant_id;

-- name: DropPosDeliveries :exec
UPDATE orders.pos_deliveries SET next_at = NULL, error = 'removed' WHERE restaurant_id = @restaurant_id AND next_at IS NOT NULL;

-- name: QueuePosEvent :exec
-- Does nothing for outlets without a till. An update goes out only for an order the till has heard of,
-- and only when the status changed (a new rider is no news to the kitchen).
INSERT INTO orders.pos_deliveries (restaurant_id, order_id, event, order_status)
SELECT w.restaurant_id, @order_id::uuid, @event::text, @order_status::text
FROM orders.pos_webhooks w
WHERE w.restaurant_id = @restaurant_id
  AND (@event::text = 'order.placed' OR EXISTS (SELECT 1 FROM orders.pos_deliveries d WHERE d.order_id = @order_id::uuid))
  AND NOT EXISTS (SELECT 1 FROM orders.pos_deliveries d WHERE d.order_id = @order_id::uuid AND d.order_status = @order_status::text);

-- name: QueuePosTest :execrows
INSERT INTO orders.pos_deliveries (restaurant_id, event) SELECT w.restaurant_id, 'test' FROM orders.pos_webhooks w WHERE w.restaurant_id = @restaurant_id;

-- name: ClaimPosDeliveries :many
-- Taken for two minutes; if this process dies, another picks them up.
UPDATE orders.pos_deliveries d SET attempts = d.attempts + 1, next_at = now() + interval '2 minutes'
FROM orders.pos_webhooks w
WHERE w.restaurant_id = d.restaurant_id AND d.id IN (
    SELECT id FROM orders.pos_deliveries WHERE next_at <= now() ORDER BY next_at LIMIT @max_rows FOR UPDATE SKIP LOCKED)
RETURNING d.id, d.restaurant_id, d.order_id, d.event, d.order_status, d.created_at, d.attempts, w.url, w.secret_version;

-- name: FinishPosDelivery :exec
UPDATE orders.pos_deliveries SET delivered_at = CASE WHEN @ok::boolean THEN now() END, next_at = sqlc.narg('next_at'),
       response_code = sqlc.narg('response_code'), error = @error
WHERE id = @id AND delivered_at IS NULL;

-- name: ListPosDeliveries :many
SELECT d.*, coalesce(o.code, '')::text AS order_code
FROM orders.pos_deliveries d LEFT JOIN orders.orders o ON o.id = d.order_id
WHERE d.restaurant_id = @restaurant_id ORDER BY d.created_at DESC LIMIT 20;

-- name: DeleteOldPosDeliveries :execrows
DELETE FROM orders.pos_deliveries WHERE created_at < now() - interval '30 days';

-- ---------- Fraud checks (#53) ----------

-- name: SawDevice :exec
INSERT INTO orders.devices (device_id, customer_id) VALUES (@device_id, @customer_id)
ON CONFLICT (device_id, customer_id) DO UPDATE SET last_at = now();

-- name: RiskState :one
-- Empty when nobody limited or blocked the customer.
SELECT coalesce((SELECT state FROM orders.risk_accounts WHERE customer_id = @customer_id), '')::text;

-- name: OpenRefundCase :one
SELECT EXISTS (SELECT 1 FROM orders.risk_cases WHERE key = @key AND status = 'open')::boolean;

-- name: SharedPhone :one
SELECT EXISTS (
    SELECT 1 FROM orders.devices a JOIN orders.devices b ON b.device_id = a.device_id
    WHERE a.customer_id = @one AND b.customer_id = @other
)::boolean;

-- name: FindSharedPhones :many
-- Phones several accounts ordered from, seen since a time.
SELECT d.device_id, array_agg(d.customer_id ORDER BY d.first_at DESC)::uuid[] AS accounts
FROM orders.devices d
WHERE d.device_id IN (SELECT r.device_id FROM orders.devices r WHERE r.last_at >= @since)
GROUP BY d.device_id HAVING count(*) >= @accounts::int
ORDER BY count(*) DESC LIMIT 200;

-- name: FindCouponDoors :many
-- Doors where several accounts each used a coupon meant for new customers.
SELECT md5(lower(regexp_replace(o.delivery_address, '[^[:alnum:]]', '', 'g')))::text AS door,
       min(o.delivery_address)::text AS address,
       array_agg(DISTINCT o.customer_id)::uuid[] AS accounts,
       array_agg(DISTINCT c.code)::text[] AS codes,
       sum(r.discount_paise)::bigint AS discount_paise
FROM orders.coupon_redemptions r
JOIN orders.coupons c ON c.id = r.coupon_id AND (c.first_order_only OR c.new_here_only)
JOIN orders.orders o ON o.id = r.order_id
WHERE o.placed_at >= @since AND o.fulfilment = 'delivery' AND o.status NOT IN ('cancelled', 'rejected')
GROUP BY 1 HAVING count(DISTINCT o.customer_id) >= @accounts::int
ORDER BY count(DISTINCT o.customer_id) DESC LIMIT 200;

-- name: FindRefundHabits :many
-- Customers refunded for complaints often, both in number and as a share of their orders.
SELECT t.customer_id, t.refunds, t.refund_paise, o.orders
FROM (SELECT x.customer_id, count(*)::int AS refunds, sum(x.refund_paise)::bigint AS refund_paise
      FROM orders.tickets x WHERE x.refund_paise > 0 AND x.created_at >= @since
      GROUP BY x.customer_id HAVING count(*) >= @refunds::int) t
CROSS JOIN LATERAL (SELECT count(*)::int AS orders FROM orders.orders y
      WHERE y.customer_id = t.customer_id AND y.placed_at >= @since AND y.status = 'delivered') o
WHERE t.refunds * 100 >= o.orders * @share_pct::int
ORDER BY t.refund_paise DESC LIMIT 200;

-- name: UpsertRiskCase :execrows
-- A closed case opens again only when it has grown since.
INSERT INTO orders.risk_cases (key, kind, accounts, strength, detail)
VALUES (@key, @kind, @accounts::uuid[], @strength, @detail)
ON CONFLICT (key) DO UPDATE SET accounts = excluded.accounts, strength = excluded.strength, detail = excluded.detail,
    status = 'open', opened_at = CASE WHEN orders.risk_cases.status = 'closed' THEN now() ELSE orders.risk_cases.opened_at END
WHERE excluded.strength > orders.risk_cases.strength;

-- name: ListRiskCases :many
SELECT * FROM orders.risk_cases
WHERE status = @status AND (sqlc.narg(kind)::text IS NULL OR kind = sqlc.narg(kind))
ORDER BY opened_at DESC, id LIMIT @lim OFFSET @off;

-- name: RiskPeople :many
-- The numbers next to each account in a case.
SELECT i.id::uuid AS customer_id,
       coalesce(a.state, '')::text AS state, coalesce(a.note, '')::text AS note,
       o.orders, o.spent_paise, o.refunds, o.refund_paise
FROM unnest(@ids::uuid[]) AS i(id)
LEFT JOIN orders.risk_accounts a ON a.customer_id = i.id
CROSS JOIN LATERAL (SELECT count(*)::int AS orders, coalesce(sum(x.total_paise), 0)::bigint AS spent_paise,
      (count(*) FILTER (WHERE x.refund_paise > 0))::int AS refunds, coalesce(sum(x.refund_paise), 0)::bigint AS refund_paise
      FROM orders.orders x WHERE x.customer_id = i.id AND x.status = 'delivered') o;

-- name: CloseRiskCase :execrows
UPDATE orders.risk_cases SET status = 'closed', note = @note, decided_by = @decided_by, decided_at = now()
WHERE id = @id AND status = 'open';

-- name: InRiskCase :one
-- Only accounts the rules pointed at, or already decided on, can be limited or blocked here.
SELECT (EXISTS (SELECT 1 FROM orders.risk_cases c WHERE c.accounts @> ARRAY[@customer_id::uuid])
     OR EXISTS (SELECT 1 FROM orders.risk_accounts a WHERE a.customer_id = @customer_id))::boolean;

-- name: SetRiskState :exec
INSERT INTO orders.risk_accounts (customer_id, state, note, decided_by) VALUES (@customer_id, @state, @note, @decided_by)
ON CONFLICT (customer_id) DO UPDATE SET state = excluded.state, note = excluded.note, decided_by = excluded.decided_by, decided_at = now();

-- name: ClearRiskState :exec
DELETE FROM orders.risk_accounts WHERE customer_id = @customer_id;

-- name: ListRiskAccounts :many
SELECT customer_id FROM orders.risk_accounts ORDER BY decided_at DESC, customer_id LIMIT @lim OFFSET @off;

-- ---------- Analytics for staff (#54) ----------

-- name: AnalyticsDays :many
-- One row per Kolkata day and zone. Checkouts nobody paid for never became orders.
SELECT (date_trunc('day', placed_at AT TIME ZONE 'Asia/Kolkata'))::date AS day, zone_id,
       count(*)::int AS orders,
       count(*) FILTER (WHERE status = 'delivered')::int AS delivered,
       count(*) FILTER (WHERE status = 'rejected')::int AS rejected,
       count(*) FILTER (WHERE status = 'cancelled')::int AS cancelled,
       coalesce(sum(items_total_paise - restaurant_discount_paise) FILTER (WHERE status = 'delivered'), 0)::bigint AS sales_paise,
       count(*) FILTER (WHERE status = 'delivered' AND fulfilment = 'delivery' AND delivered_at IS NOT NULL)::int AS timed,
       coalesce(sum(extract(epoch FROM delivered_at - placed_at)) FILTER (WHERE status = 'delivered' AND fulfilment = 'delivery'), 0)::bigint AS delivery_seconds,
       count(*) FILTER (WHERE status = 'delivered' AND fulfilment = 'delivery' AND eta_minutes > 0
                          AND delivered_at > placed_at + eta_minutes * interval '1 minute')::int AS late
FROM orders.orders
WHERE placed_at >= @from_at AND placed_at < @to_at AND status NOT IN ('awaiting_payment', 'scheduled') AND cancel_reason <> @unpaid
GROUP BY 1, 2 ORDER BY 1, 2;

-- name: AnalyticsReasons :many
SELECT zone_id, status, cancel_reason, count(*)::int AS orders
FROM orders.orders
WHERE placed_at >= @from_at AND placed_at < @to_at AND status IN ('cancelled', 'rejected') AND cancel_reason <> @unpaid
GROUP BY 1, 2, 3 ORDER BY 4 DESC, 3 LIMIT 200;

-- name: AnalyticsCohorts :many
-- Customers grouped by the week or month of their first delivered order, and
-- how many of each group ordered in every period since. A zone means the
-- zone of the first order.
SELECT c.start, (date_trunc(CAST(@unit AS text), o.placed_at AT TIME ZONE 'Asia/Kolkata'))::date AS period,
       count(DISTINCT c.customer_id)::int AS customers
FROM (
    SELECT n.customer_id, (date_trunc(CAST(@unit AS text), n.placed_at AT TIME ZONE 'Asia/Kolkata'))::date AS start
    FROM (
        SELECT DISTINCT ON (f.customer_id) f.customer_id, f.placed_at, f.zone_id
        FROM orders.orders f WHERE f.status = 'delivered'
        ORDER BY f.customer_id, f.placed_at
    ) n
    WHERE n.placed_at >= CAST(@from_at AS timestamptz) AND (sqlc.narg('zone_id')::uuid IS NULL OR n.zone_id = sqlc.narg('zone_id')::uuid)
) c JOIN orders.orders o ON o.customer_id = c.customer_id AND o.status = 'delivered'
GROUP BY 1, 2 ORDER BY 1, 2;
