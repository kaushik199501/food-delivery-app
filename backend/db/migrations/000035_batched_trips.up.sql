-- Two orders on one trip (#49).
ALTER TABLE dispatch.jobs
    ADD COLUMN promised_at       timestamptz,          -- what the customer was told
    ADD COLUMN ready_by          timestamptz,          -- when the kitchen expects to be done (or was)
    -- Both orders of a shared trip carry the first order id here.
    ADD COLUMN trip_id           uuid,
    ADD COLUMN pickup_seq        smallint NOT NULL DEFAULT 1,
    ADD COLUMN drop_seq          smallint NOT NULL DEFAULT 1,
    -- An added order pays for the extra distance only. This keeps what it
    -- pays alone, given back if the other order falls away.
    ADD COLUMN full_payout_paise bigint;

ALTER TABLE dispatch.offers
    -- Set when the order is offered as an addition to the trip in hand.
    ADD COLUMN batch_paise bigint,
    ADD COLUMN extra_m     integer NOT NULL DEFAULT 0;

-- The trips a new order could join: a rider on the way to a kitchen near by.
CREATE INDEX jobs_joinable ON dispatch.jobs (pickup_lat, pickup_lng)
    WHERE status = 'assigned' AND picked_up_at IS NULL AND trip_id IS NULL;
-- What a rider is carrying now.
CREATE INDEX jobs_rider_active ON dispatch.jobs (rider_id) WHERE status = 'assigned';
CREATE INDEX jobs_trip ON dispatch.jobs (trip_id) WHERE trip_id IS NOT NULL;
