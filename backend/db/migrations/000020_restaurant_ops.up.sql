-- Restaurant operations (#29): orders a kitchen doesn't answer in time are
-- rejected for it, and repeated misses alert ops and then pause the restaurant.

-- Finds the orders still waiting for the kitchen (oldest first).
CREATE INDEX orders_placed_waiting ON orders.orders (placed_at) WHERE status = 'placed';

-- Counts a restaurant's recent misses.
CREATE INDEX orders_restaurant_missed ON orders.orders (restaurant_id, placed_at)
    WHERE status = 'rejected' AND cancel_reason = 'no_response';

-- What ops sees: a restaurant that keeps missing orders.
CREATE TABLE orders.restaurant_alerts (
    id              bigserial PRIMARY KEY,
    restaurant_id   uuid NOT NULL,
    restaurant_name text NOT NULL,
    kind            text NOT NULL CHECK (kind IN ('missed', 'paused')),
    misses          integer NOT NULL CHECK (misses > 0),
    created_at      timestamptz NOT NULL DEFAULT now(),
    resolved_at     timestamptz,
    resolved_by     uuid
);

CREATE INDEX restaurant_alerts_open ON orders.restaurant_alerts (created_at DESC) WHERE resolved_at IS NULL;
CREATE INDEX restaurant_alerts_restaurant ON orders.restaurant_alerts (restaurant_id, created_at DESC);
