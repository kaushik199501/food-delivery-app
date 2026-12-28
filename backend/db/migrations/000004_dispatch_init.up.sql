-- Dispatch service: finds a delivery partner for each accepted order.
-- Live rider positions, online state and "busy" flags live in Redis;
-- Postgres keeps the jobs, every offer sent and the payout owed per trip.
CREATE SCHEMA IF NOT EXISTS dispatch;

-- One job per order that needs a rider. A copy of what dispatch needs from
-- the order event, so dispatch never reads the orders schema.
CREATE TABLE dispatch.jobs (
    order_id        uuid PRIMARY KEY,
    order_code      text NOT NULL,
    customer_id     uuid NOT NULL,
    restaurant_id   uuid NOT NULL,
    pickup_lat      double precision NOT NULL,
    pickup_lng      double precision NOT NULL,
    drop_lat        double precision NOT NULL,
    drop_lng        double precision NOT NULL,
    trip_m          integer NOT NULL,
    payout_paise    bigint NOT NULL,
    status          text NOT NULL DEFAULT 'searching'
                    CHECK (status IN ('searching', 'assigned', 'delivered', 'cancelled')),
    rider_id        uuid,
    round           integer NOT NULL DEFAULT 0,
    round_at        timestamptz,
    created_at      timestamptz NOT NULL DEFAULT now(),
    assigned_at     timestamptz,
    finished_at     timestamptz
);

-- The retry loop scans searching jobs by when their last round went out.
CREATE INDEX jobs_searching ON dispatch.jobs (round_at) WHERE status = 'searching';
-- Rider earnings and history.
CREATE INDEX jobs_rider_finished ON dispatch.jobs (rider_id, finished_at DESC) WHERE rider_id IS NOT NULL;

CREATE TABLE dispatch.offers (
    order_id      uuid NOT NULL REFERENCES dispatch.jobs (order_id) ON DELETE CASCADE,
    rider_id      uuid NOT NULL,
    round         integer NOT NULL,
    pickup_m      integer NOT NULL,            -- rider to restaurant when offered
    status        text NOT NULL DEFAULT 'offered'
                  CHECK (status IN ('offered', 'accepted', 'declined', 'expired', 'lost')),
    offered_at    timestamptz NOT NULL DEFAULT now(),
    expires_at    timestamptz NOT NULL,
    responded_at  timestamptz,
    PRIMARY KEY (order_id, rider_id)
);

-- A rider's open offers, newest first.
CREATE INDEX offers_rider_open ON dispatch.offers (rider_id, offered_at DESC) WHERE status = 'offered';
