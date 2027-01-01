-- Membership plan (#40): plans the marketing team manages, and the periods customers buy.
CREATE TABLE orders.member_plans (
    id                       uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    name                     text NOT NULL CHECK (char_length(name) BETWEEN 1 AND 40),
    price_paise              bigint NOT NULL CHECK (price_paise > 0),      -- GST included
    days                     integer NOT NULL CHECK (days BETWEEN 1 AND 366),
    free_delivery            boolean NOT NULL DEFAULT true,
    free_delivery_min_paise  bigint NOT NULL DEFAULT 0 CHECK (free_delivery_min_paise >= 0),
    discount_bps             integer NOT NULL DEFAULT 0 CHECK (discount_bps BETWEEN 0 AND 5000),
    discount_max_paise       bigint NOT NULL DEFAULT 0 CHECK (discount_max_paise >= 0),  -- 0 = no cap
    discount_min_paise       bigint NOT NULL DEFAULT 0 CHECK (discount_min_paise >= 0),
    refund_days              integer NOT NULL DEFAULT 7 CHECK (refund_days BETWEEN 0 AND 30),
    is_active                boolean NOT NULL DEFAULT true,
    created_by               uuid,
    created_at               timestamptz NOT NULL DEFAULT now(),
    updated_at               timestamptz NOT NULL DEFAULT now()
);

-- One row per period bought. The plan's terms are copied, so editing a plan
-- never changes what somebody already paid for.
CREATE TABLE orders.memberships (
    id                       uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    customer_id              uuid NOT NULL,
    plan_id                  uuid NOT NULL REFERENCES orders.member_plans (id),
    plan_name                text NOT NULL,
    price_paise              bigint NOT NULL,
    days                     integer NOT NULL,
    free_delivery            boolean NOT NULL,
    free_delivery_min_paise  bigint NOT NULL,
    discount_bps             integer NOT NULL,
    discount_max_paise       bigint NOT NULL,
    discount_min_paise       bigint NOT NULL,
    refund_days              integer NOT NULL,
    status                   text NOT NULL DEFAULT 'pending' CHECK (status IN ('pending', 'active', 'cancelled')),
    method                   text NOT NULL CHECK (method IN ('online', 'wallet')),
    idempotency_key          text NOT NULL,
    starts_at                timestamptz,
    ends_at                  timestamptz,
    paid_at                  timestamptz,
    cancelled_at             timestamptz,
    refund_to                text NOT NULL DEFAULT '',
    reminded_at              timestamptz,
    created_at               timestamptz NOT NULL DEFAULT now(),
    CHECK (status <> 'active' OR (starts_at IS NOT NULL AND ends_at > starts_at AND paid_at IS NOT NULL)),
    UNIQUE (customer_id, idempotency_key)
);
-- Every quote asks "is this customer a member now?".
CREATE INDEX memberships_live ON orders.memberships (customer_id, ends_at) WHERE status = 'active';
CREATE INDEX memberships_by_plan ON orders.memberships (plan_id) WHERE status = 'active';
CREATE INDEX memberships_to_remind ON orders.memberships (ends_at) WHERE status = 'active' AND reminded_at IS NULL;

ALTER TABLE orders.orders
    ADD COLUMN membership_id           uuid REFERENCES orders.memberships (id),
    -- The part of discount_paise the membership gave.
    ADD COLUMN member_saving_paise     bigint NOT NULL DEFAULT 0 CHECK (member_saving_paise >= 0),
    -- The part of discount_paise that was off the delivery fee (0 before #40).
    ADD COLUMN delivery_discount_paise bigint NOT NULL DEFAULT 0 CHECK (delivery_discount_paise >= 0);
CREATE INDEX orders_by_membership ON orders.orders (membership_id) WHERE membership_id IS NOT NULL;

ALTER TABLE payments.payments DROP CONSTRAINT payments_purpose_check,
    ADD CONSTRAINT payments_purpose_check CHECK (purpose IN ('order', 'tip', 'membership'));
ALTER TABLE payments.refunds DROP CONSTRAINT refunds_kind_check,
    ADD CONSTRAINT refunds_kind_check CHECK (kind IN ('order', 'support', 'tip', 'membership'));
ALTER TABLE payments.wallet_txns DROP CONSTRAINT wallet_txns_kind_check,
    ADD CONSTRAINT wallet_txns_kind_check CHECK (kind IN
        ('refund', 'support_refund', 'order_payment', 'tip', 'adjustment', 'forfeit', 'membership', 'membership_refund'));
