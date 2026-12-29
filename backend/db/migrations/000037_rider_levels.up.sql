-- Rider levels from ratings, acceptance and completion (#51).
ALTER TABLE dispatch.riders
    ADD COLUMN level          text NOT NULL DEFAULT 'bronze' CHECK (level IN ('bronze', 'silver', 'gold')),
    ADD COLUMN level_reviewed date NOT NULL DEFAULT current_date; -- the last review that could lower it (Mondays)

-- The customer's stars for the delivery, from order.rated.
ALTER TABLE dispatch.jobs ADD COLUMN stars smallint CHECK (stars BETWEEN 1 AND 5);
UPDATE dispatch.jobs j SET stars = r.delivery_stars
FROM orders.ratings r
WHERE r.order_id = j.order_id AND r.rider_id = j.rider_id AND r.delivery_stars IS NOT NULL;

-- Four weeks of offers for one rider, and of finished trips for everyone.
CREATE INDEX offers_rider_time ON dispatch.offers (rider_id, offered_at DESC);
CREATE INDEX offers_time ON dispatch.offers (offered_at);
CREATE INDEX jobs_finished ON dispatch.jobs (finished_at) WHERE rider_id IS NOT NULL;
