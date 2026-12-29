DROP INDEX dispatch.jobs_finished;
DROP INDEX dispatch.offers_time;
DROP INDEX dispatch.offers_rider_time;
ALTER TABLE dispatch.jobs DROP COLUMN stars;
ALTER TABLE dispatch.riders DROP COLUMN level_reviewed, DROP COLUMN level;
