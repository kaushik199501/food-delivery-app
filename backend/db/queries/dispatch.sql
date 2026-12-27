-- name: CreateJob :one
-- Returns no row when the job already exists (event redelivered).
INSERT INTO dispatch.jobs (order_id, order_code, customer_id, restaurant_id, pickup_lat, pickup_lng, drop_lat, drop_lng, trip_m, payout_paise)
VALUES (@order_id, @order_code, @customer_id, @restaurant_id, @pickup_lat, @pickup_lng, @drop_lat, @drop_lng, @trip_m, @payout_paise)
ON CONFLICT (order_id) DO NOTHING
RETURNING *;

-- name: GetJob :one
SELECT * FROM dispatch.jobs WHERE order_id = @order_id;

-- name: GetJobForUpdate :one
SELECT * FROM dispatch.jobs WHERE order_id = @order_id FOR UPDATE;

-- name: StartRound :exec
UPDATE dispatch.jobs SET round = round + 1, round_at = now()
WHERE order_id = @order_id AND status = 'searching';

-- name: DueJobs :many
-- Searching jobs whose last round has run out, oldest first.
SELECT * FROM dispatch.jobs
WHERE status = 'searching' AND (round_at IS NULL OR round_at < @before)
ORDER BY round_at NULLS FIRST
LIMIT @max_jobs
FOR UPDATE SKIP LOCKED;

-- name: ClaimJob :one
-- First accept wins: only one rider can move a searching job to assigned.
UPDATE dispatch.jobs SET status = 'assigned', rider_id = @rider_id, assigned_at = now()
WHERE order_id = @order_id AND status = 'searching'
RETURNING *;

-- name: ReleaseJob :exec
UPDATE dispatch.jobs SET status = 'searching', rider_id = NULL, assigned_at = NULL, round_at = NULL
WHERE order_id = @order_id AND status = 'assigned' AND rider_id = @rider_id;

-- name: FinishJob :one
UPDATE dispatch.jobs SET status = @status, finished_at = now()
WHERE order_id = @order_id AND status IN ('searching', 'assigned')
RETURNING *;

-- name: ReOffer :exec
-- Sends (or sends again, in a later round) the job to one rider.
INSERT INTO dispatch.offers (order_id, rider_id, round, pickup_m, expires_at)
VALUES (@order_id, @rider_id, @round, @pickup_m, @expires_at)
ON CONFLICT (order_id, rider_id) DO UPDATE
SET status = 'offered', round = EXCLUDED.round, pickup_m = EXCLUDED.pickup_m,
    offered_at = now(), expires_at = EXCLUDED.expires_at, responded_at = NULL
WHERE dispatch.offers.status <> 'accepted';

-- name: OfferedRiders :many
SELECT rider_id FROM dispatch.offers WHERE order_id = @order_id;

-- name: GetOpenOffer :one
SELECT * FROM dispatch.offers
WHERE order_id = @order_id AND rider_id = @rider_id AND status = 'offered' AND expires_at > now();

-- name: SetOfferStatus :exec
UPDATE dispatch.offers SET status = @status, responded_at = now()
WHERE order_id = @order_id AND rider_id = @rider_id AND status = 'offered';

-- name: CloseOffers :exec
-- Marks every still-open offer on an order (lost when someone else took it,
-- expired when the round ran out or the order ended).
UPDATE dispatch.offers SET status = @status, responded_at = now()
WHERE order_id = @order_id AND status = 'offered';

-- name: ListRiderOffers :many
SELECT o.order_id, o.pickup_m, o.offered_at, o.expires_at,
       j.order_code, j.pickup_lat, j.pickup_lng, j.drop_lat, j.drop_lng, j.trip_m, j.payout_paise
FROM dispatch.offers o
JOIN dispatch.jobs j ON j.order_id = o.order_id
WHERE o.rider_id = @rider_id AND o.status = 'offered' AND o.expires_at > now() AND j.status = 'searching'
ORDER BY o.offered_at DESC;

-- name: RiderEarnings :one
SELECT count(*)::int AS trips, coalesce(sum(payout_paise), 0)::bigint AS payout_paise
FROM dispatch.jobs
WHERE rider_id = @rider_id AND status = 'delivered' AND finished_at >= @since;

-- name: ListRiderTrips :many
SELECT * FROM dispatch.jobs
WHERE rider_id = @rider_id AND status = 'delivered'
ORDER BY finished_at DESC
LIMIT @max_trips;

-- name: ExpediteJob :exec
-- After a decline, start the next round now if nobody else still holds an open offer.
UPDATE dispatch.jobs j SET round_at = NULL
WHERE j.order_id = @order_id AND j.status = 'searching'
  AND NOT EXISTS (
    SELECT 1 FROM dispatch.offers o
    WHERE o.order_id = j.order_id AND o.status = 'offered' AND o.expires_at > now()
  );

-- name: GetSetting :one
SELECT value FROM dispatch.settings WHERE key = @key;

-- name: PutSetting :exec
INSERT INTO dispatch.settings (key, value, updated_by, updated_at)
VALUES (@key, @value, @updated_by, now())
ON CONFLICT (key) DO UPDATE SET value = EXCLUDED.value, updated_by = EXCLUDED.updated_by, updated_at = now();
