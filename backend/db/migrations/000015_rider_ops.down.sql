DROP TABLE IF EXISTS dispatch.outbox;
DROP TABLE IF EXISTS dispatch.unreachable;
DROP TABLE IF EXISTS dispatch.sos_alerts;
DROP TABLE IF EXISTS dispatch.incentive_awards;
DROP TABLE IF EXISTS dispatch.incentives;
DROP TABLE IF EXISTS dispatch.cash_deposits;
UPDATE dispatch.jobs SET status = 'cancelled' WHERE status = 'undeliverable';
ALTER TABLE dispatch.jobs
    DROP CONSTRAINT jobs_status_check,
    ADD CONSTRAINT jobs_status_check CHECK (status IN ('searching', 'assigned', 'delivered', 'cancelled')),
    DROP COLUMN picked_up_at,
    DROP COLUMN tip_paise,
    DROP COLUMN cash_paise;
DROP TABLE IF EXISTS dispatch.riders;
