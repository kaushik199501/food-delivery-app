-- Rider shifts, attendance, and extra pay in rain or a rush (#50).
CREATE TABLE dispatch.shifts (
    id           uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    zone_id      uuid,                                       -- NULL = riders of every zone
    starts_at    timestamptz NOT NULL,
    ends_at      timestamptz NOT NULL,
    seats        integer     NOT NULL CHECK (seats BETWEEN 1 AND 500),
    bonus_paise  bigint      NOT NULL DEFAULT 0 CHECK (bonus_paise BETWEEN 0 AND 200000), -- for turning up
    cancelled_at timestamptz,
    created_by   uuid,
    created_at   timestamptz NOT NULL DEFAULT now(),
    CHECK (ends_at > starts_at AND ends_at <= starts_at + interval '12 hours')
);
CREATE INDEX shifts_starts ON dispatch.shifts (starts_at);
CREATE INDEX shifts_ends ON dispatch.shifts (ends_at);

CREATE TABLE dispatch.shift_bookings (
    id             uuid        NOT NULL UNIQUE DEFAULT gen_random_uuid(),
    shift_id       uuid        NOT NULL REFERENCES dispatch.shifts (id) ON DELETE CASCADE,
    rider_id       uuid        NOT NULL,
    status         text        NOT NULL DEFAULT 'booked' CHECK (status IN ('booked', 'cancelled', 'attended', 'missed')),
    online_seconds integer     NOT NULL DEFAULT 0,           -- counted from location pings during the shift
    last_seen_at   timestamptz,
    reminded_at    timestamptz,
    settled_at     timestamptz,
    bonus_paise    bigint      NOT NULL DEFAULT 0,           -- paid
    booked_at      timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (shift_id, rider_id)
);
CREATE INDEX shift_bookings_rider ON dispatch.shift_bookings (rider_id, booked_at DESC);
CREATE INDEX shift_bookings_open ON dispatch.shift_bookings (shift_id) WHERE status = 'booked';

-- Extra pay per trip that ops switch on for a zone (or everywhere) until a set time.
CREATE TABLE dispatch.boosts (
    id          uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    zone_id     uuid,
    reason      text        NOT NULL CHECK (reason IN ('rain', 'demand', 'late_night', 'festival')),
    extra_paise bigint      NOT NULL CHECK (extra_paise BETWEEN 100 AND 10000),
    starts_at   timestamptz NOT NULL DEFAULT now(),
    ends_at     timestamptz NOT NULL,
    created_by  uuid
);
CREATE INDEX boosts_ends ON dispatch.boosts (ends_at);

ALTER TABLE dispatch.jobs
    ADD COLUMN zone_id      uuid,
    ADD COLUMN extra_paise  bigint NOT NULL DEFAULT 0,       -- already inside payout_paise
    ADD COLUMN extra_reason text   NOT NULL DEFAULT '';

-- The zone an order was delivered in: extra pay now, reports later (#54).
ALTER TABLE orders.orders ADD COLUMN zone_id uuid;
