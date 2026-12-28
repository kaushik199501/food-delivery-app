-- Support and disputes (#27): complaints about an order, with photos, an
-- automatic refund when the rules allow, otherwise a person decides. The
-- restaurant sees complaints about its food and can accept or dispute.
CREATE TABLE orders.tickets (
    id                  uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    order_id            uuid NOT NULL REFERENCES orders.orders (id),
    order_code          text NOT NULL,
    customer_id         uuid NOT NULL,
    restaurant_id       uuid NOT NULL,
    rider_id            uuid,
    issue               text NOT NULL CHECK (issue IN ('missing_items', 'wrong_items', 'damaged', 'quality', 'not_delivered', 'payment', 'other')),
    -- [{line_no, quantity}] for item problems.
    items               jsonb NOT NULL DEFAULT '[]',
    -- What those items cost the customer (after their share of any discount).
    claimed_paise       bigint NOT NULL DEFAULT 0 CHECK (claimed_paise >= 0),
    note                text NOT NULL DEFAULT '',
    photos              text[] NOT NULL DEFAULT '{}',             -- blob keys
    status              text NOT NULL DEFAULT 'open' CHECK (status IN ('open', 'resolved', 'rejected')),
    auto                boolean NOT NULL DEFAULT false,           -- refunded by the rules, no person involved
    -- Why it waits for a person (shown to agents).
    escalated_reason    text NOT NULL DEFAULT '',
    refund_paise        bigint NOT NULL DEFAULT 0 CHECK (refund_paise >= 0),
    refund_to           text NOT NULL DEFAULT '' CHECK (refund_to IN ('', 'source', 'wallet')),
    fault               text NOT NULL DEFAULT '' CHECK (fault IN ('', 'restaurant', 'rider', 'platform', 'customer', 'none')),
    -- Taken from the restaurant's payout when it was at fault.
    restaurant_charge_paise bigint NOT NULL DEFAULT 0 CHECK (restaurant_charge_paise >= 0),
    -- The restaurant's answer: pending until it accepts or disputes.
    restaurant_status   text NOT NULL DEFAULT 'none' CHECK (restaurant_status IN ('none', 'pending', 'accepted', 'disputed', 'upheld', 'waived')),
    restaurant_note     text NOT NULL DEFAULT '',
    resolution_note     text NOT NULL DEFAULT '',                 -- shown to the customer
    agent_id            uuid,
    created_at          timestamptz NOT NULL DEFAULT now(),
    resolved_at         timestamptz,
    updated_at          timestamptz NOT NULL DEFAULT now(),
    UNIQUE (order_id)                                             -- one complaint per order
);
CREATE INDEX tickets_queue ON orders.tickets (created_at) WHERE status = 'open';
CREATE INDEX tickets_disputed ON orders.tickets (updated_at) WHERE restaurant_status = 'disputed';
CREATE INDEX tickets_recent ON orders.tickets (created_at DESC);
CREATE INDEX tickets_restaurant ON orders.tickets (restaurant_id, created_at DESC);
CREATE INDEX tickets_customer_refunds ON orders.tickets (customer_id, resolved_at) WHERE refund_paise > 0;

-- A support refund is a second refund on a delivered order.
ALTER TABLE payments.refunds ADD COLUMN kind text NOT NULL DEFAULT 'order' CHECK (kind IN ('order', 'support'));
DROP INDEX payments.refunds_one_per_order;
CREATE UNIQUE INDEX refunds_once ON payments.refunds (order_id, kind);

ALTER TABLE payments.wallet_txns DROP CONSTRAINT IF EXISTS wallet_txns_kind_check;
ALTER TABLE payments.wallet_txns ADD CONSTRAINT wallet_txns_kind_check CHECK (kind IN ('refund', 'support_refund', 'order_payment', 'adjustment'));

-- Restaurant payouts: complaint charges and charges given back.
ALTER TABLE ledger.restaurant_lines DROP CONSTRAINT IF EXISTS restaurant_lines_kind_check;
ALTER TABLE ledger.restaurant_lines ADD CONSTRAINT restaurant_lines_kind_check CHECK (kind IN ('sale', 'compensation', 'penalty', 'complaint', 'complaint_waived'));
