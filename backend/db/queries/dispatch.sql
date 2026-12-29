-- name: CreateJob :one
-- Returns no row when the job already exists (event redelivered).
INSERT INTO dispatch.jobs (order_id, order_code, customer_id, restaurant_id, pickup_lat, pickup_lng, drop_lat, drop_lng, trip_m, payout_paise, cash_paise, tip_paise, promised_at, ready_by, zone_id, extra_paise, extra_reason)
VALUES (@order_id, @order_code, @customer_id, @restaurant_id, @pickup_lat, @pickup_lng, @drop_lat, @drop_lng, @trip_m, @payout_paise, @cash_paise, @tip_paise, @promised_at, @ready_by, @zone_id, @extra_paise, @extra_reason)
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
       j.order_code, j.pickup_lat, j.pickup_lng, j.drop_lat, j.drop_lng, j.trip_m, j.extra_paise, j.extra_reason,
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
SELECT rider_id, full_name, zone_id, vehicle, vehicle_number, kyc_status, kyc_masked, kyc_checks, kyc_at, cash_paise, created_at, level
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
-- Daily targets and shift bonuses.
SELECT date_trunc('week', x.day)::date AS week, coalesce(sum(x.bonus_paise), 0)::bigint AS bonus_paise
FROM (
    SELECT a.day, a.bonus_paise FROM dispatch.incentive_awards a WHERE a.rider_id = @rider_id AND a.created_at >= @since
    UNION ALL
    SELECT (b.settled_at AT TIME ZONE 'Asia/Kolkata')::date, b.bonus_paise FROM dispatch.shift_bookings b
    WHERE b.rider_id = @rider_id AND b.status = 'attended' AND b.settled_at >= @since
) x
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

-- ---------- Shifts and extra pay (#50) ----------

-- name: CreateShifts :many
-- The same shift on several days in a row.
INSERT INTO dispatch.shifts (zone_id, starts_at, ends_at, seats, bonus_paise, created_by)
SELECT sqlc.narg(zone_id)::uuid, d.starts_at, d.starts_at + make_interval(mins => @minutes::integer), @seats::integer, @bonus_paise::bigint, @created_by::uuid
FROM unnest(@starts::timestamptz[]) AS d (starts_at)
RETURNING id;

-- name: GetShiftForUpdate :one
SELECT * FROM dispatch.shifts WHERE id = @id FOR UPDATE;

-- name: CountShiftBooked :one
SELECT count(*)::int FROM dispatch.shift_bookings WHERE shift_id = @shift_id AND status = 'booked';

-- name: ShiftClash :one
-- Whether the rider has another booking that overlaps these hours.
SELECT EXISTS (
    SELECT 1 FROM dispatch.shift_bookings b JOIN dispatch.shifts s ON s.id = b.shift_id
    WHERE b.rider_id = @rider_id AND b.status = 'booked' AND s.id <> @shift_id AND s.starts_at < @ends_at AND s.ends_at > @starts_at
)::boolean;

-- name: BookShift :exec
INSERT INTO dispatch.shift_bookings (shift_id, rider_id) VALUES (@shift_id, @rider_id)
ON CONFLICT (shift_id, rider_id) DO UPDATE SET status = 'booked', booked_at = now(), reminded_at = NULL
WHERE dispatch.shift_bookings.status = 'cancelled';

-- name: CancelBooking :execrows
UPDATE dispatch.shift_bookings SET status = 'cancelled' WHERE shift_id = @shift_id AND rider_id = @rider_id AND status = 'booked';

-- name: RiderShifts :many
-- Shifts still to come for this zone (or the rider has booked), with seats left.
SELECT s.id, s.zone_id, s.starts_at, s.ends_at, s.seats, s.bonus_paise,
       (SELECT count(*) FROM dispatch.shift_bookings x WHERE x.shift_id = s.id AND x.status = 'booked')::int AS booked,
       (b.rider_id IS NOT NULL)::boolean AS mine, coalesce(b.online_seconds, 0)::int AS online_seconds
FROM dispatch.shifts s
LEFT JOIN dispatch.shift_bookings b ON b.shift_id = s.id AND b.rider_id = @rider_id AND b.status = 'booked'
WHERE s.ends_at > @now AND s.starts_at < @until AND s.cancelled_at IS NULL
  AND (s.zone_id IS NULL OR s.zone_id = sqlc.narg(zone_id) OR b.rider_id IS NOT NULL)
ORDER BY s.starts_at, s.ends_at
LIMIT 100;

-- name: PastShifts :many
SELECT s.id, s.zone_id, s.starts_at, s.ends_at, b.status, b.online_seconds, b.bonus_paise
FROM dispatch.shift_bookings b JOIN dispatch.shifts s ON s.id = b.shift_id
WHERE b.rider_id = @rider_id AND b.status IN ('attended', 'missed') AND s.ends_at > @since
ORDER BY s.starts_at DESC
LIMIT 30;

-- name: NextShift :one
SELECT s.id, s.zone_id, s.starts_at, s.ends_at, s.bonus_paise, b.online_seconds
FROM dispatch.shift_bookings b JOIN dispatch.shifts s ON s.id = b.shift_id
WHERE b.rider_id = @rider_id AND b.status = 'booked' AND s.ends_at > @now AND s.starts_at < @until
ORDER BY s.starts_at LIMIT 1;

-- name: CountAttendance :exec
-- One location ping during a booked shift. Gaps over 90 seconds are time away;
-- at most one write every 30 seconds.
UPDATE dispatch.shift_bookings b
SET online_seconds = b.online_seconds + CASE WHEN b.last_seen_at > @here_after::timestamptz
        THEN extract(epoch FROM (CAST(@now AS timestamptz) - b.last_seen_at))::int ELSE 0 END,
    last_seen_at = @now::timestamptz
FROM dispatch.shifts s
WHERE s.id = b.shift_id AND b.rider_id = @rider_id AND b.status = 'booked'
  AND s.starts_at <= @now::timestamptz AND s.ends_at > @now::timestamptz
  AND (b.last_seen_at IS NULL OR b.last_seen_at <= @count_before::timestamptz);

-- name: SettleShifts :many
-- Shifts that are over: attended (and the bonus earned) or missed.
UPDATE dispatch.shift_bookings b
SET status = CASE WHEN b.online_seconds * 100.0 >= extract(epoch FROM s.ends_at - s.starts_at) * @attend_pct::int THEN 'attended' ELSE 'missed' END,
    bonus_paise = CASE WHEN b.online_seconds * 100.0 >= extract(epoch FROM s.ends_at - s.starts_at) * @attend_pct::int THEN s.bonus_paise ELSE 0 END,
    settled_at = @now::timestamptz
FROM dispatch.shifts s
WHERE s.id = b.shift_id AND b.status = 'booked' AND s.ends_at < @ended_before::timestamptz
RETURNING b.id, b.rider_id, b.status, b.bonus_paise, s.starts_at, s.ends_at;

-- name: RemindShifts :many
UPDATE dispatch.shift_bookings b SET reminded_at = @now::timestamptz
FROM dispatch.shifts s
WHERE s.id = b.shift_id AND b.status = 'booked' AND b.reminded_at IS NULL
  AND s.starts_at > @now::timestamptz AND s.starts_at <= @until::timestamptz
RETURNING b.id, b.rider_id, s.starts_at, s.ends_at;

-- name: CancelShift :one
UPDATE dispatch.shifts SET cancelled_at = @now::timestamptz WHERE id = @id AND cancelled_at IS NULL AND starts_at > @now::timestamptz RETURNING starts_at, ends_at;

-- name: CancelShiftBookings :many
UPDATE dispatch.shift_bookings SET status = 'cancelled' WHERE shift_id = @shift_id AND status = 'booked' RETURNING id, rider_id;

-- name: AdminShifts :many
SELECT s.*, count(b.*) FILTER (WHERE b.status = 'booked')::int AS booked,
       count(b.*) FILTER (WHERE b.status = 'attended')::int AS attended,
       count(b.*) FILTER (WHERE b.status = 'missed')::int AS missed
FROM dispatch.shifts s LEFT JOIN dispatch.shift_bookings b ON b.shift_id = s.id
WHERE s.starts_at >= @since AND s.starts_at < @until
GROUP BY s.id ORDER BY s.starts_at LIMIT 300;

-- name: ShiftRiders :many
SELECT b.rider_id, coalesce(r.full_name, '')::text AS name, b.status, b.online_seconds, b.last_seen_at, b.bonus_paise
FROM dispatch.shift_bookings b LEFT JOIN dispatch.riders r ON r.rider_id = b.rider_id
WHERE b.shift_id = @shift_id ORDER BY b.booked_at;

-- name: ShiftBonusBetween :one
SELECT coalesce(sum(bonus_paise), 0)::bigint FROM dispatch.shift_bookings
WHERE rider_id = @rider_id AND status = 'attended' AND settled_at >= @since;

-- name: ActiveBoosts :many
SELECT * FROM dispatch.boosts WHERE ends_at > @now AND starts_at <= @now ORDER BY extra_paise DESC;

-- name: EndBoosts :execrows
-- Ends what is on for this zone (NULL is everywhere).
UPDATE dispatch.boosts SET ends_at = @now::timestamptz
WHERE ends_at > @now::timestamptz AND zone_id IS NOT DISTINCT FROM sqlc.narg(zone_id)::uuid;

-- name: StartBoost :one
INSERT INTO dispatch.boosts (zone_id, reason, extra_paise, starts_at, ends_at, created_by)
VALUES (@zone_id, @reason, @extra_paise, @starts_at, @ends_at, @created_by) RETURNING *;

-- ---------- Levels (#51) ----------

-- name: SetJobStars :exec
UPDATE dispatch.jobs SET stars = @stars WHERE order_id = @order_id AND rider_id = @rider_id;

-- name: RiderStats :one
-- One rider since a time. Offers to add a second order never count, nor do
-- offers someone else took or orders that were cancelled.
SELECT t.trips, t.rating, t.ratings, o.accepted, o.refused, o.taken_away
FROM (
    SELECT count(*)::int AS trips, coalesce(avg(j.stars), 0)::float8 AS rating, count(j.stars)::int AS ratings
    FROM dispatch.jobs j
    WHERE j.rider_id = @rider_id AND j.status IN ('delivered', 'undeliverable') AND j.finished_at >= @since
) t, (
    SELECT count(*) FILTER (WHERE f.status = 'accepted')::int AS accepted,
           count(*) FILTER (WHERE f.status IN ('declined', 'expired') AND k.status <> 'cancelled')::int AS refused,
           count(*) FILTER (WHERE f.status = 'reassigned')::int AS taken_away
    FROM dispatch.offers f JOIN dispatch.jobs k ON k.order_id = f.order_id
    WHERE f.rider_id = @rider_id::uuid AND f.offered_at >= @since AND f.batch_paise IS NULL
) o;

-- name: AllRiderStats :many
-- The same for every rider who worked, plus those with a level to lose.
SELECT r.rider_id, r.level, r.level_reviewed, coalesce(t.trips, 0)::int AS trips, coalesce(t.rating, 0)::float8 AS rating,
       coalesce(t.ratings, 0)::int AS ratings, coalesce(o.accepted, 0)::int AS accepted, coalesce(o.refused, 0)::int AS refused,
       coalesce(o.taken_away, 0)::int AS taken_away
FROM dispatch.riders r
LEFT JOIN (
    SELECT j.rider_id, count(*) AS trips, avg(j.stars) AS rating, count(j.stars) AS ratings
    FROM dispatch.jobs j
    WHERE j.rider_id IS NOT NULL AND j.status IN ('delivered', 'undeliverable') AND j.finished_at >= @since
    GROUP BY j.rider_id
) t ON t.rider_id = r.rider_id
LEFT JOIN (
    SELECT f.rider_id, count(*) FILTER (WHERE f.status = 'accepted') AS accepted,
           count(*) FILTER (WHERE f.status IN ('declined', 'expired') AND k.status <> 'cancelled') AS refused,
           count(*) FILTER (WHERE f.status = 'reassigned') AS taken_away
    FROM dispatch.offers f JOIN dispatch.jobs k ON k.order_id = f.order_id
    WHERE f.offered_at >= @since AND f.batch_paise IS NULL
    GROUP BY f.rider_id
) o ON o.rider_id = r.rider_id
WHERE t.trips > 0 OR r.level <> 'bronze';

-- name: SetRiderLevel :execrows
UPDATE dispatch.riders SET level = @level, updated_at = now() WHERE rider_id = @rider_id AND level = @old_level;

-- name: MarkLevelsReviewed :exec
UPDATE dispatch.riders SET level_reviewed = @monday WHERE level_reviewed < @monday;

-- name: RiderBanks :many
-- Where rider pay goes (#52): the masked bank details of verified riders.
SELECT rider_id, full_name, kyc_masked FROM dispatch.riders WHERE rider_id = ANY(@rider_ids::uuid[]) AND kyc_status = 'verified';

-- name: FlagLocation :exec
-- Counts a false-looking position on the rider's open case (#53).
INSERT INTO dispatch.risk_cases (rider_id, mocked, jumps, worst_kmh, first_at, last_at)
VALUES (@rider_id, @mocked, @jumps, @worst_kmh, @at, @at)
ON CONFLICT (rider_id) WHERE status = 'open' DO UPDATE SET
    mocked = dispatch.risk_cases.mocked + excluded.mocked, jumps = dispatch.risk_cases.jumps + excluded.jumps,
    worst_kmh = greatest(dispatch.risk_cases.worst_kmh, excluded.worst_kmh), last_at = excluded.last_at;

-- name: ListRiderRisk :many
-- Open cases with enough signs to look at, or closed ones.
SELECT c.id, c.rider_id, c.mocked, c.jumps, c.worst_kmh, c.first_at, c.last_at, c.status, c.note, c.decided_at,
       coalesce(r.full_name, '')::text AS full_name, coalesce(r.level, '')::text AS level
FROM dispatch.risk_cases c LEFT JOIN dispatch.riders r ON r.rider_id = c.rider_id
WHERE c.status = @status AND c.mocked + c.jumps >= @signs::int
ORDER BY c.last_at DESC LIMIT @lim OFFSET @off;

-- name: CloseRiderRisk :execrows
UPDATE dispatch.risk_cases SET status = 'closed', note = @note, decided_by = @decided_by, decided_at = now()
WHERE id = @id AND status = 'open';

-- name: IsRider :one
SELECT EXISTS (SELECT 1 FROM dispatch.riders WHERE rider_id = @rider_id)::boolean;
