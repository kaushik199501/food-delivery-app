-- Saved delivery addresses (#16). The pin (lat/lng) is what riders navigate
-- to; the text parts are what they read at the door.
CREATE TABLE identity.addresses (
    id          uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    user_id     uuid NOT NULL REFERENCES identity.users (id) ON DELETE CASCADE,
    label       text NOT NULL CHECK (label IN ('home', 'work', 'other')),
    label_note  text NOT NULL DEFAULT '' CHECK (length(label_note) <= 30),
    house       text NOT NULL CHECK (length(house) BETWEEN 1 AND 100),
    area        text NOT NULL CHECK (length(area) BETWEEN 3 AND 200),
    landmark    text NOT NULL DEFAULT '' CHECK (length(landmark) <= 100),
    lat         double precision NOT NULL CHECK (lat BETWEEN -90 AND 90),
    lng         double precision NOT NULL CHECK (lng BETWEEN -180 AND 180),
    is_default  boolean NOT NULL DEFAULT false,
    created_at  timestamptz NOT NULL DEFAULT now(),
    updated_at  timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX addresses_user ON identity.addresses (user_id, created_at DESC);
-- At most one default per user.
CREATE UNIQUE INDEX addresses_one_default ON identity.addresses (user_id) WHERE is_default;
