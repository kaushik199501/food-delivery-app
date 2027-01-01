DROP INDEX dispatch.jobs_trip, dispatch.jobs_rider_active, dispatch.jobs_joinable;
ALTER TABLE dispatch.offers DROP COLUMN extra_m, DROP COLUMN batch_paise;
ALTER TABLE dispatch.jobs DROP COLUMN full_payout_paise, DROP COLUMN drop_seq, DROP COLUMN pickup_seq,
    DROP COLUMN trip_id, DROP COLUMN ready_by, DROP COLUMN promised_at;
