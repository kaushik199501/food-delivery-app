-- Business insights (#47): how many people opened a menu and put something in
-- the cart, by day. Only counts are stored; who it was never reaches the table.
CREATE TABLE catalog.menu_visits (
    restaurant_id uuid   NOT NULL REFERENCES catalog.restaurants (id) ON DELETE CASCADE,
    day           date   NOT NULL,
    menu          bigint NOT NULL DEFAULT 0 CHECK (menu >= 0),
    cart          bigint NOT NULL DEFAULT 0 CHECK (cart >= 0),
    PRIMARY KEY (restaurant_id, day)
);

-- New or returning: a customer's first delivered order at an outlet.
CREATE INDEX orders_restaurant_customer ON orders.orders (restaurant_id, customer_id, placed_at) WHERE status = 'delivered';
