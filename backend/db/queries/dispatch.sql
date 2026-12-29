-- name: CreateJob :one
-- Returns no row when the job already exists (event redelivered).
INSERT INTO dispatch.jobs (order_id, order_code, customer_id, restaurant_id, pickup_lat, pickup_lng, drop_lat, drop_lng, trip_m, payout_paise, cash_paise, tip_paise, promised_at, ready_by)
VALUES (@order_id, @order_code, @customer_id, @restaurant_id, @pickup_lat, @pickup_lng, @drop_lat, @drop_lng, @trip_m, @payout_paise, @cash_paise, @tip_paise, @promised_at, @ready_by)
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
-- Back to searching, at its full pay if it had joined another trip.
UPDATE dispatch.jobs SET status = 'searching', rider_id = NULL, assigned_at = NULL, round_at = NULL,
    trip_id = NULL, pickup_seq = 1, drop_seq = 1,
    payout_paise = coalesce(full_payout_paise, payout_paise), full_payout_paise = NULL
WHERE order_id = @order_id AND status = 'assigned' AND rider_id = @rider_id;

-- name: FinishJob :one
UPDATE dispatch.jobs SET status = @status, finished_at = now()
WHERE order_id = @order_id AND status IN ('searching', 'assigned')
RETURNING *;

-- name: ReOffer :exec
-- Sends (or sends again, in a later round) the job to one rider.
INSERT INTO dispatch.offers (order_id, rider_id, round, pickup_m, expires_at, batch_paise, extra_m)
VALUES (@order_id, @rider_id, @round, @pickup_m, @expires_at, sqlc.narg(batch_paise), @extra_m)
ON CONFLICT (order_id, rider_id) DO UPDATE
SET status = 'offered', round = EXCLUDED.round, pickup_m = EXCLUDED.pickup_m,
    offered_at = now(), expires_at = EXCLUDED.expires_at, responded_at = NULL,
    batch_paise = EXCLUDED.batch_paise, extra_m = EXCLUDED.extra_m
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
       j.order_code, j.pickup_lat, j.pickup_lng, j.drop_lat, j.drop_lng, j.trip_m,
       coalesce(o.batch_paise, j.payout_paise)::bigint AS payout_paise,
       (o.batch_paise IS NOT NULL)::boolean AS added, o.extra_m
FROM dispatch.offers o
JOIN dispatch.jobs j ON j.order_id = o.order_id
WHERE o.rider_id = @rider_id AND o.status = 'offered' AND o.expires_at > now() AND j.status = 'searching'
ORDER BY o.offered_at DESC;

-- name: RiderEarnings :one
-- Trips that pay: delivered, or ended at a door nobody opened.
SELECT count(*)::int AS trips, coalesce(sum(payout_paise), 0)::bigint AS payout_paise,
       coalesce(sum(tip_paise) FILTER (WHERE status = 'delivered'), 0)::bigint AS tip_paise
FROM dispatch.jobs
WHERE rider_id = @rider_id AND status IN ('delivered', 'undeliverable') AND finished_at >= @since;

-- name: CountDeliveredSince :one
SELECT count(*)::int FROM dispatch.jobs
WHERE rider_id = @rider_id AND status = 'delivered' AND finished_at >= @since;

-- name: ListRiderTrips :many
SELECT * FROM dispatch.jobs
WHERE rider_id = @rider_id AND status IN ('delivered', 'undeliverable')
ORDER BY finished_at DESC
LIMIT @max_trips;

-- name: SetPickedUp :exec
UPDATE dispatch.jobs SET picked_up_at = now()
WHERE order_id = @order_id AND status = 'assigned' AND picked_up_at IS NULL;

-- name: SetReady :exec
-- The kitchen says the food is ready.
UPDATE dispatch.jobs SET ready_by = now() WHERE order_id = @order_id AND status IN ('searching', 'assigned');

-- ---------- Two orders on one trip (#49) ----------

-- name: ActiveJobs :many
-- What the rider has now, in the order they should drop it off.
SELECT * FROM dispatch.jobs WHERE rider_id = @rider_id AND status = 'assigned' ORDER BY drop_seq, assigned_at;

-- name: JoinableJobs :many
-- Trips with one order, not picked up yet, at a kitchen in this box.
SELECT * FROM dispatch.jobs
WHERE status = 'assigned' AND picked_up_at IS NULL AND trip_id IS NULL AND promised_at IS NOT NULL
  AND pickup_lat BETWEEN @lat_min AND @lat_max AND pickup_lng BETWEEN @lng_min AND @lng_max
ORDER BY assigned_at DESC
LIMIT 20;

-- name: JobsByIDs :many
SELECT * FROM dispatch.jobs WHERE order_id = ANY(@order_ids::uuid[]);

-- name: OpenTrip :one
-- Makes a one-order trip a shared one, if it still can be.
UPDATE dispatch.jobs SET trip_id = order_id, pickup_seq = @pickup_seq, drop_seq = @drop_seq
WHERE order_id = @order_id AND rider_id = @rider_id AND status = 'assigned' AND picked_up_at IS NULL AND trip_id IS NULL
RETURNING *;

-- name: ClaimForTrip :one
UPDATE dispatch.jobs SET status = 'assigned', rider_id = @rider_id, assigned_at = now(), trip_id = @trip_id,
    pickup_seq = @pickup_seq, drop_seq = @drop_seq, full_payout_paise = payout_paise, payout_paise = @payout_paise
WHERE order_id = @order_id AND status = 'searching'
RETURNING *;

-- name: LeaveTrip :exec
-- The other order fell away: this one is an ordinary trip again, at full pay.
UPDATE dispatch.jobs SET trip_id = NULL, pickup_seq = 1, drop_seq = 1,
    payout_paise = coalesce(full_payout_paise, payout_paise), full_payout_paise = NULL
WHERE trip_id = @trip_id AND order_id <> @order_id AND status = 'assigned';

-- name: OpenOffersOf :many
SELECT * FROM dispatch.offers WHERE rider_id = @rider_id AND status = 'offered' AND expires_at > now();

-- name: MakeBatchOffer :exec
UPDATE dispatch.offers SET batch_paise = @batch_paise, extra_m = @extra_m
WHERE order_id = @order_id AND rider_id = @rider_id AND status = 'offered';

-- name: CloseRiderOffers :exec
UPDATE dispatch.offers SET status = 'lost', responded_at = now() WHERE rider_id = @rider_id AND status = 'offered';

-- name: EndBatchOffers :exec
-- The trip these would have joined is over: they are ordinary offers again.
UPDATE dispatch.offers SET batch_paise = NULL, extra_m = 0
WHERE rider_id = @rider_id AND status = 'offered' AND batch_paise IS NOT NULL;

-- name: SetJobTip :exec
UPDATE dispatch.jobs SET tip_paise = @tip_paise WHERE order_id = @order_id;

-- ---------- Riders (#24) ----------

-- name: GetRider :one
SELECT * FROM dispatch.riders WHERE rider_id = @rider_id;

-- name: SaveRiderKYC :one
INSERT INTO dispatch.riders (rider_id, full_name, vehicle, vehicle_number, kyc_status, kyc_sealed, kyc_masked, kyc_checks, kyc_at)
VALUES (@rider_id, @full_name, @vehicle, @vehicle_number, @kyc_status, @kyc_sealed, @kyc_masked, @kyc_checks, now())
ON CONFLICT (rider_id) DO UPDATE SET
    full_name = EXCLUDED.full_name, vehicle = EXCLUDED.vehicle, vehicle_number = EXCLUDED.vehicle_number,
    kyc_status = EXCLUDED.kyc_status, kyc_sealed = EXCLUDED.kyc_sealed, kyc_masked = EXCLUDED.kyc_masked,
    kyc_checks = EXCLUDED.kyc_checks, kyc_at = now(), updated_at = now()
RETURNING *;

-- name: SetRiderZone :one
INSERT INTO dispatch.riders (rider_id, zone_id) VALUES (@rider_id, @zone_id)
ON CONFLICT (rider_id) DO UPDATE SET zone_id = EXCLUDED.zone_id, updated_at = now()
RETURNING *;

-- name: AddRiderCash :exec
-- Cash collected at the door (positive) or handed in (negative).
INSERT INTO dispatch.riders (rider_id, cash_paise) VALUES (@rider_id, @delta_paise)
ON CONFLICT (rider_id) DO UPDATE SET cash_paise = dispatch.riders.cash_paise + EXCLUDED.cash_paise, updated_at = now();

-- name: RidersOverCash :many
-- Of these riders, the ones holding at least the cash limit (one query per round).
SELECT rider_id FROM dispatch.riders
WHERE rider_id = ANY(@rider_ids::uuid[]) AND cash_paise >= @limit_paise;

-- name: AdminListRiders :many
SELECT rider_id, full_name, zone_id, vehicle, vehicle_number, kyc_status, kyc_masked, kyc_checks, kyc_at, cash_paise, created_at
FROM dispatch.riders
WHERE (sqlc.narg(kyc_status)::text IS NULL OR kyc_status = sqlc.narg(kyc_status))
  AND (sqlc.narg(search)::text IS NULL OR full_name ILIKE '%' || sqlc.narg(search) || '%' OR vehicle_number ILIKE '%' || sqlc.narg(search) || '%')
ORDER BY created_at DESC
LIMIT 200;

-- name: InsertDeposit :one
INSERT INTO dispatch.cash_deposits (rider_id, amount_paise, method, reference, recorded_by)
VALUES (@rider_id, @amount_paise, @method, @reference, @recorded_by)
RETURNING *;

-- name: ListDeposits :many
SELECT * FROM dispatch.cash_deposits WHERE rider_id = @rider_id ORDER BY created_at DESC LIMIT @max_rows;

-- ---------- Incentives ----------

-- name: ListIncentives :many
SELECT * FROM dispatch.incentives ORDER BY active DESC, ends_on DESC, created_at DESC LIMIT 200;

-- name: RunningIncentives :many
-- Active on this day, for this zone or every zone.
SELECT * FROM dispatch.incentives
WHERE active AND starts_on <= @day AND ends_on >= @day
  AND (zone_id IS NULL OR zone_id = sqlc.narg(zone_id))
ORDER BY trips_target;

-- name: CreateIncentive :one
INSERT INTO dispatch.incentives (title, zone_id, trips_target, bonus_paise, starts_on, ends_on, active, created_by)
VALUES (@title, @zone_id, @trips_target, @bonus_paise, @starts_on, @ends_on, @active, @created_by)
RETURNING *;

-- name: UpdateIncentive :one
UPDATE dispatch.incentives SET title = @title, zone_id = @zone_id, trips_target = @trips_target, bonus_paise = @bonus_paise,
    starts_on = @starts_on, ends_on = @ends_on, active = @active
WHERE id = @id
RETURNING *;

-- name: AwardIncentive :one
-- No row when this bonus was already given today.
INSERT INTO dispatch.incentive_awards (incentive_id, rider_id, day, bonus_paise)
VALUES (@incentive_id, @rider_id, @day, @bonus_paise)
ON CONFLICT DO NOTHING
RETURNING *;

-- name: AwardsOn :many
SELECT * FROM dispatch.incentive_awards WHERE rider_id = @rider_id AND day = @day;

-- ---------- Weekly statement ----------

-- name: WeeklyTrips :many
-- Per IST week (Monday start) since @since.
SELECT date_trunc('week', finished_at AT TIME ZONE 'Asia/Kolkata')::date AS week,
       count(*)::int AS trips,
       coalesce(sum(payout_paise), 0)::bigint AS payout_paise,
       coalesce(sum(tip_paise) FILTER (WHERE status = 'delivered'), 0)::bigint AS tip_paise,
       coalesce(sum(cash_paise) FILTER (WHERE status = 'delivered'), 0)::bigint AS cash_paise
FROM dispatch.jobs
WHERE rider_id = @rider_id AND status IN ('delivered', 'undeliverable') AND finished_at >= @since
GROUP BY 1;

-- name: WeeklyBonuses :many
SELECT date_trunc('week', day)::date AS week, coalesce(sum(bonus_paise), 0)::bigint AS bonus_paise
FROM dispatch.incentive_awards
WHERE rider_id = @rider_id AND created_at >= @since
GROUP BY 1;

-- name: WeeklyDeposits :many
SELECT date_trunc('week', created_at AT TIME ZONE 'Asia/Kolkata')::date AS week, coalesce(sum(amount_paise), 0)::bigint AS deposit_paise
FROM dispatch.cash_deposits
WHERE rider_id = @rider_id AND created_at >= @since
GROUP BY 1;

-- ---------- SOS ----------

-- name: RecentOpenSOS :one
SELECT * FROM dispatch.sos_alerts
WHERE rider_id = @rider_id AND resolved_at IS NULL AND created_at > now() - interval '30 minutes'
ORDER BY created_at DESC LIMIT 1;

-- name: InsertSOS :one
INSERT INTO dispatch.sos_alerts (rider_id, order_id, lat, lng) VALUES (@rider_id, @order_id, @lat, @lng)
RETURNING *;

-- name: ListSOS :many
SELECT s.*, coalesce(r.full_name, '')::text AS rider_name, r.vehicle_number
FROM dispatch.sos_alerts s
LEFT JOIN dispatch.riders r ON r.rider_id = s.rider_id
WHERE (NOT @open_only::boolean OR s.resolved_at IS NULL)
ORDER BY s.created_at DESC
LIMIT 100;

-- name: ResolveSOS :one
UPDATE dispatch.sos_alerts SET resolved_at = now(), resolved_by = @resolved_by, note = @note
WHERE id = @id AND resolved_at IS NULL
RETURNING *;

-- ---------- Customer not reachable ----------

-- name: StartUnreachable :one
INSERT INTO dispatch.unreachable (order_id, rider_id) VALUES (@order_id, @rider_id)
ON CONFLICT (order_id) DO UPDATE SET rider_id = dispatch.unreachable.rider_id
RETURNING *;

-- name: GetUnreachable :one
SELECT * FROM dispatch.unreachable WHERE order_id = @order_id;

-- name: CountUnreachableCall :one
UPDATE dispatch.unreachable SET calls = calls + 1, last_call_at = now()
WHERE order_id = @order_id AND rider_id = @rider_id AND closed_at IS NULL
RETURNING *;

-- name: CloseUnreachable :one
UPDATE dispatch.unreachable SET photo_key = @photo_key, outcome = @outcome, closed_at = now()
WHERE order_id = @order_id AND rider_id = @rider_id
RETURNING *;

-- ---------- Outbox ----------

-- name: InsertOutbox :exec
INSERT INTO dispatch.outbox (topic, key, payload) VALUES (@topic, @key, @payload);

-- name: ClaimOutbox :many
SELECT id, topic, key, payload FROM dispatch.outbox
WHERE published_at IS NULL ORDER BY id LIMIT @max_rows FOR UPDATE SKIP LOCKED;

-- name: MarkOutboxPublished :exec
UPDATE dispatch.outbox SET published_at = now() WHERE id = ANY(@ids::bigint[]);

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

-- Admin operations (#30)

-- name: OpenJobs :many
-- Orders on the live map: looking for a rider, or on the way.
SELECT * FROM dispatch.jobs WHERE status IN ('searching', 'assigned') ORDER BY created_at LIMIT 500;

-- name: RiderNames :many
SELECT rider_id, full_name, vehicle FROM dispatch.riders WHERE rider_id = ANY(@rider_ids::uuid[]);

-- name: SetOfferReassigned :exec
-- The rider's accepted offer ends when ops gives the trip to someone else.
UPDATE dispatch.offers SET status = 'reassigned', responded_at = now()
WHERE order_id = @order_id AND rider_id = @rider_id AND status = 'accepted';

-- name: ReassignedRiders :many
SELECT rider_id FROM dispatch.offers WHERE order_id = @order_id AND status = 'reassigned';
