-- Rider operations (#24): rider profile and KYC, zone, cash in hand and
-- deposits, incentives, SOS alerts, the customer-not-reachable flow, and an
-- outbox for money events the ledger books (deposits, bonuses).

-- One row per rider who has started KYC. Identity keeps the login (phone,
-- name, date of birth); dispatch keeps what it needs to send work.
CREATE TABLE dispatch.riders (
    rider_id        uuid PRIMARY KEY,
    full_name       text NOT NULL DEFAULT '',          -- as on the driving licence
    zone_id         uuid,                              -- catalog zone the rider works in
    vehicle         text NOT NULL DEFAULT ''
                    CHECK (vehicle IN ('', 'bicycle', 'scooter', 'motorbike', 'ev_scooter')),
    vehicle_number  text NOT NULL DEFAULT '',          -- number plate (public)
    kyc_status      text NOT NULL DEFAULT 'none' CHECK (kyc_status IN ('none', 'verified', 'failed')),
    kyc_sealed      bytea,                             -- licence, PAN, bank (AES-GCM, KYC_ENCRYPTION_KEY)
    kyc_masked      jsonb NOT NULL DEFAULT '{}',       -- last 4 characters of each number
    kyc_checks      jsonb NOT NULL DEFAULT '{}',       -- result per document (no numbers)
    kyc_at          timestamptz,
    -- Cash collected on cash-on-delivery orders and not yet deposited.
    cash_paise      bigint NOT NULL DEFAULT 0,
    created_at      timestamptz NOT NULL DEFAULT now(),
    updated_at      timestamptz NOT NULL DEFAULT now()
);

-- Admin list: newest first, filtered by KYC state; incentives by zone.
CREATE INDEX riders_kyc_created ON dispatch.riders (kyc_status, created_at DESC);
CREATE INDEX riders_zone ON dispatch.riders (zone_id) WHERE zone_id IS NOT NULL;

ALTER TABLE dispatch.jobs
    ADD COLUMN cash_paise   bigint NOT NULL DEFAULT 0,   -- to collect at the door (cash on delivery)
    ADD COLUMN tip_paise    bigint NOT NULL DEFAULT 0,
    ADD COLUMN picked_up_at timestamptz,
    DROP CONSTRAINT jobs_status_check,
    ADD CONSTRAINT jobs_status_check CHECK (status IN ('searching', 'assigned', 'delivered', 'undeliverable', 'cancelled'));

-- Cash a rider handed in (at a hub, or by UPI to the company account).
CREATE TABLE dispatch.cash_deposits (
    id            uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    rider_id      uuid NOT NULL,
    amount_paise  bigint NOT NULL CHECK (amount_paise > 0),
    method        text NOT NULL CHECK (method IN ('hub', 'upi')),
    reference     text NOT NULL DEFAULT '',
    recorded_by   uuid,
    created_at    timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX cash_deposits_rider ON dispatch.cash_deposits (rider_id, created_at DESC);

-- Daily trip targets: "finish N trips today, earn ₹X extra".
CREATE TABLE dispatch.incentives (
    id            uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    title         text NOT NULL CHECK (length(title) BETWEEN 1 AND 80),
    zone_id       uuid,                                -- NULL = every zone
    trips_target  integer NOT NULL CHECK (trips_target BETWEEN 1 AND 100),
    bonus_paise   bigint NOT NULL CHECK (bonus_paise BETWEEN 100 AND 500000),
    starts_on     date NOT NULL,
    ends_on       date NOT NULL,
    active        boolean NOT NULL DEFAULT true,
    created_by    uuid,
    created_at    timestamptz NOT NULL DEFAULT now(),
    CHECK (ends_on >= starts_on)
);
CREATE INDEX incentives_running ON dispatch.incentives (ends_on) WHERE active;

-- A bonus earned: at most once per incentive, rider and day.
CREATE TABLE dispatch.incentive_awards (
    id            uuid NOT NULL UNIQUE DEFAULT gen_random_uuid(),
    incentive_id  uuid NOT NULL REFERENCES dispatch.incentives (id),
    rider_id      uuid NOT NULL,
    day           date NOT NULL,
    bonus_paise   bigint NOT NULL,
    created_at    timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (incentive_id, rider_id, day)
);
CREATE INDEX incentive_awards_rider ON dispatch.incentive_awards (rider_id, created_at DESC);

-- The rider's emergency button.
CREATE TABLE dispatch.sos_alerts (
    id           uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    rider_id     uuid NOT NULL,
    order_id     uuid,
    lat          double precision,
    lng          double precision,
    created_at   timestamptz NOT NULL DEFAULT now(),
    resolved_at  timestamptz,
    resolved_by  uuid,
    note         text NOT NULL DEFAULT ''
);
CREATE INDEX sos_open ON dispatch.sos_alerts (created_at DESC) WHERE resolved_at IS NULL;
CREATE INDEX sos_rider ON dispatch.sos_alerts (rider_id, created_at DESC);

-- Customer not reachable at the door: wait, call, photo, then close.
CREATE TABLE dispatch.unreachable (
    order_id      uuid PRIMARY KEY REFERENCES dispatch.jobs (order_id) ON DELETE CASCADE,
    rider_id      uuid NOT NULL,
    started_at    timestamptz NOT NULL DEFAULT now(),
    calls         integer NOT NULL DEFAULT 0,
    last_call_at  timestamptz,
    photo_key     text NOT NULL DEFAULT '',
    outcome       text CHECK (outcome IN ('return', 'discard')),
    closed_at     timestamptz
);

-- Money events for the ledger, written in the same transaction as the change.
CREATE TABLE dispatch.outbox (
    id           bigserial PRIMARY KEY,
    topic        text NOT NULL,
    key          text NOT NULL,
    payload      jsonb NOT NULL,
    created_at   timestamptz NOT NULL DEFAULT now(),
    published_at timestamptz
);
CREATE INDEX dispatch_outbox_unpublished ON dispatch.outbox (id) WHERE published_at IS NULL;
