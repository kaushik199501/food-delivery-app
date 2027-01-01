-- Group orders (#38): people add their own dishes to one shared cart by link;
-- the host locks it and pays.
CREATE TABLE orders.groups (
    id              uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    code            text NOT NULL UNIQUE,                    -- in the link people share
    host_id         uuid NOT NULL,                           -- identity.users
    restaurant_id   uuid NOT NULL,
    restaurant_name text NOT NULL,
    status          text NOT NULL DEFAULT 'open' CHECK (status IN ('open', 'locked', 'ordered', 'cancelled')),
    order_id        uuid REFERENCES orders.orders (id) ON DELETE SET NULL,
    version         integer NOT NULL DEFAULT 1,              -- goes up with every change
    expires_at      timestamptz NOT NULL,
    created_at      timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX groups_host_live ON orders.groups (host_id) WHERE status IN ('open', 'locked');
CREATE INDEX groups_order ON orders.groups (order_id) WHERE order_id IS NOT NULL;
CREATE INDEX groups_created ON orders.groups (created_at);

CREATE TABLE orders.group_members (
    group_id  uuid NOT NULL REFERENCES orders.groups (id) ON DELETE CASCADE,
    user_id   uuid NOT NULL,
    name      text NOT NULL,
    -- Their dishes as priced when saved: [{item_id, name, unit_price_paise, quantity, …}].
    lines     jsonb NOT NULL DEFAULT '[]',
    done      boolean NOT NULL DEFAULT false,
    joined_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (group_id, user_id)
);
CREATE INDEX group_members_user ON orders.group_members (user_id);

-- Who a dish in a group order is for: on the bag, and in the split.
ALTER TABLE orders.order_items
    ADD COLUMN member_id uuid,
    ADD COLUMN for_name  text NOT NULL DEFAULT '';
CREATE INDEX order_items_member ON orders.order_items (member_id) WHERE member_id IS NOT NULL;
