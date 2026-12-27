-- Delivery zones and opening hours (#17).

-- A zone is an area we deliver in. When at least one zone exists, a customer
-- can order only from restaurants in the same zone as their address, and a
-- paused zone (heavy rain, a strike) takes no orders.
CREATE TABLE catalog.zones (
    id           uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    name         text NOT NULL UNIQUE CHECK (length(name) BETWEEN 2 AND 60),
    area         geography(Polygon, 4326) NOT NULL,
    is_paused    boolean NOT NULL DEFAULT false,
    pause_reason text NOT NULL DEFAULT '' CHECK (length(pause_reason) <= 120),
    created_at   timestamptz NOT NULL DEFAULT now(),
    updated_at   timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX zones_area_gist ON catalog.zones USING gist (area);

-- Opening hours in Kolkata time. A restaurant with no rows is open all day.
-- closes < opens means the slot runs past midnight (e.g. 18:00 to 02:00).
CREATE TABLE catalog.restaurant_hours (
    restaurant_id uuid NOT NULL REFERENCES catalog.restaurants (id) ON DELETE CASCADE,
    day_of_week   smallint NOT NULL CHECK (day_of_week BETWEEN 0 AND 6), -- 0 = Sunday
    opens         time NOT NULL,
    closes        time NOT NULL CHECK (closes <> opens),
    PRIMARY KEY (restaurant_id, day_of_week, opens)
);
