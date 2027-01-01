-- Favourites (#34): restaurants and dishes a customer saved, and their own
-- named collections of them. user_id belongs to identity (no cross-schema key).
CREATE TABLE catalog.favourites (
    id            uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    user_id       uuid NOT NULL,
    restaurant_id uuid NOT NULL REFERENCES catalog.restaurants (id) ON DELETE CASCADE,
    -- Set for a dish; empty when the restaurant itself is the favourite.
    item_id       uuid REFERENCES catalog.menu_items (id) ON DELETE CASCADE,
    created_at    timestamptz NOT NULL DEFAULT now()
);
CREATE UNIQUE INDEX favourites_restaurant_once ON catalog.favourites (user_id, restaurant_id) WHERE item_id IS NULL;
CREATE UNIQUE INDEX favourites_item_once ON catalog.favourites (user_id, item_id) WHERE item_id IS NOT NULL;
CREATE INDEX favourites_user ON catalog.favourites (user_id, created_at DESC);
-- For the cascades when a restaurant or dish is deleted.
CREATE INDEX favourites_restaurant ON catalog.favourites (restaurant_id);
CREATE INDEX favourites_item ON catalog.favourites (item_id) WHERE item_id IS NOT NULL;

CREATE TABLE catalog.favourite_lists (
    id         uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    user_id    uuid NOT NULL,
    name       text NOT NULL CHECK (char_length(name) BETWEEN 1 AND 40),
    created_at timestamptz NOT NULL DEFAULT now()
);
CREATE UNIQUE INDEX favourite_lists_name ON catalog.favourite_lists (user_id, lower(name));

CREATE TABLE catalog.favourite_list_entries (
    list_id      uuid NOT NULL REFERENCES catalog.favourite_lists (id) ON DELETE CASCADE,
    favourite_id uuid NOT NULL REFERENCES catalog.favourites (id) ON DELETE CASCADE,
    added_at     timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (list_id, favourite_id)
);
CREATE INDEX favourite_list_entries_favourite ON catalog.favourite_list_entries (favourite_id);
