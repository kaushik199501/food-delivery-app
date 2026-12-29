-- Party orders (#43): a customer asks for food for many people on a later
-- day, the restaurant answers with a price, and a deposit holds the date.
CREATE TABLE orders.party_settings (
    restaurant_id    uuid PRIMARY KEY,
    enabled          boolean NOT NULL DEFAULT false,
    min_notice_hours integer NOT NULL DEFAULT 48 CHECK (min_notice_hours BETWEEN 12 AND 336),
    max_per_day      integer NOT NULL DEFAULT 2 CHECK (max_per_day BETWEEN 1 AND 50),
    min_order_paise  bigint NOT NULL DEFAULT 500000 CHECK (min_order_paise >= 0),
    -- The restaurant brings the food itself; otherwise the customer collects it.
    delivers         boolean NOT NULL DEFAULT false,
    updated_at       timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE orders.parties (
    id                 uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    code               text NOT NULL,
    customer_id        uuid NOT NULL,
    restaurant_id      uuid NOT NULL,
    restaurant_name    text NOT NULL,
    restaurant_lat     double precision NOT NULL,
    restaurant_lng     double precision NOT NULL,
    -- requested > quoted > confirmed (deposit paid) > paid > started (an order in the kitchen)
    status             text NOT NULL DEFAULT 'requested' CHECK (status IN
        ('requested', 'quoted', 'confirmed', 'paid', 'started', 'declined', 'cancelled', 'expired')),
    event_at           timestamptz NOT NULL,
    guests             integer NOT NULL CHECK (guests BETWEEN 1 AND 2000),
    fulfilment         text NOT NULL CHECK (fulfilment IN ('pickup', 'restaurant')),
    address            text NOT NULL DEFAULT '',
    lat                double precision NOT NULL DEFAULT 0,
    lng                double precision NOT NULL DEFAULT 0,
    note               text NOT NULL DEFAULT '',
    lines              jsonb NOT NULL DEFAULT '[]', -- what the customer asked for
    reply_by           timestamptz NOT NULL,

    quote_lines        jsonb NOT NULL DEFAULT '[]', -- what the restaurant offers
    quote_note         text NOT NULL DEFAULT '',
    bill               jsonb,
    total_paise        bigint NOT NULL DEFAULT 0 CHECK (total_paise >= 0),
    deposit_paise      bigint NOT NULL DEFAULT 0 CHECK (deposit_paise BETWEEN 0 AND total_paise),
    quoted_at          timestamptz,
    quote_expires_at   timestamptz,
    balance_due_at     timestamptz,
    free_cancel_until  timestamptz,

    deposit_method     text NOT NULL DEFAULT '',
    deposit_paid_paise bigint NOT NULL DEFAULT 0, -- the whole total when paid at once
    balance_method     text NOT NULL DEFAULT '',
    balance_paid_paise bigint NOT NULL DEFAULT 0,
    confirmed_at       timestamptz,
    reminded_at        timestamptz,

    closed_by          text NOT NULL DEFAULT '', -- customer, restaurant, admin, unpaid
    close_reason       text NOT NULL DEFAULT '',
    refund_paise       bigint NOT NULL DEFAULT 0,
    closed_at          timestamptz,
    order_id           uuid REFERENCES orders.orders (id),
    idempotency_key    text NOT NULL,
    created_at         timestamptz NOT NULL DEFAULT now(),
    UNIQUE (customer_id, idempotency_key),
    CHECK (deposit_paid_paise + balance_paid_paise <= total_paise),
    CHECK (status NOT IN ('paid', 'started') OR deposit_paid_paise + balance_paid_paise = total_paise)
);
CREATE INDEX parties_by_customer ON orders.parties (customer_id, created_at DESC);
CREATE INDEX parties_by_restaurant ON orders.parties (restaurant_id, event_at DESC);
CREATE INDEX parties_open ON orders.parties (restaurant_id, event_at) WHERE status IN ('requested', 'quoted', 'confirmed', 'paid');
CREATE INDEX parties_newest ON orders.parties (created_at DESC);
-- The worker looks only at these.
CREATE INDEX parties_waiting ON orders.parties (event_at) WHERE status IN ('requested', 'quoted', 'confirmed', 'paid');

-- "restaurant": the restaurant brings a party order with its own people.
ALTER TABLE orders.orders DROP CONSTRAINT orders_fulfilment_check,
    ADD CONSTRAINT orders_fulfilment_check CHECK (fulfilment IN ('delivery', 'pickup', 'restaurant')),
    ADD COLUMN party_id uuid;
ALTER TABLE orders.order_items DROP CONSTRAINT order_items_quantity_check,
    ADD CONSTRAINT order_items_quantity_check CHECK (quantity BETWEEN 1 AND 2000);

ALTER TABLE payments.payments DROP CONSTRAINT payments_purpose_check,
    ADD CONSTRAINT payments_purpose_check CHECK (purpose IN ('order', 'tip', 'membership', 'gift_card', 'party_deposit', 'party_balance'));
ALTER TABLE payments.refunds DROP CONSTRAINT refunds_kind_check,
    ADD CONSTRAINT refunds_kind_check CHECK (kind IN ('order', 'support', 'tip', 'membership', 'gift_card', 'party_deposit', 'party_balance'));
ALTER TABLE payments.wallet_txns DROP CONSTRAINT wallet_txns_kind_check,
    ADD CONSTRAINT wallet_txns_kind_check CHECK (kind IN
        ('refund', 'support_refund', 'order_payment', 'tip', 'adjustment', 'forfeit', 'membership', 'membership_refund',
         'referral', 'gift_card', 'party_deposit', 'party_balance', 'party_deposit_refund', 'party_balance_refund'));
