-- #22: payments, refunds, the customer wallet and reconciliation.

-- Online orders wait for the payment before the restaurant sees them.
ALTER TABLE orders.orders DROP CONSTRAINT orders_status_check,
    ADD CONSTRAINT orders_status_check CHECK (status IN
        ('awaiting_payment', 'placed', 'accepted', 'ready', 'picked_up', 'delivered', 'rejected', 'cancelled'));
ALTER TABLE orders.orders DROP CONSTRAINT orders_payment_method_check,
    ADD CONSTRAINT orders_payment_method_check CHECK (payment_method IN ('cod', 'online', 'wallet'));
ALTER TABLE orders.orders
    ADD COLUMN payment_expires_at timestamptz,               -- awaiting_payment: cancelled after this
    ADD COLUMN refund_to text NOT NULL DEFAULT '' CHECK (refund_to IN ('', 'source', 'wallet'));
-- The expiry job reads the few orders waiting for payment.
CREATE INDEX orders_awaiting_payment ON orders.orders (payment_expires_at) WHERE status = 'awaiting_payment';

CREATE SCHEMA IF NOT EXISTS payments;

-- One row per attempt to pay for an order online (a retry is a new attempt).
CREATE TABLE payments.payments (
    id                  uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    order_id            uuid NOT NULL,
    customer_id         uuid NOT NULL,
    amount_paise        bigint NOT NULL CHECK (amount_paise > 0),
    provider            text NOT NULL,
    provider_order_id   text NOT NULL UNIQUE,
    provider_payment_id text UNIQUE,
    method              text NOT NULL DEFAULT '' CHECK (method IN ('', 'upi', 'card', 'netbanking', 'wallet_app')),
    status              text NOT NULL DEFAULT 'created' CHECK (status IN ('created', 'captured', 'failed')),
    failure_reason      text NOT NULL DEFAULT '',
    created_at          timestamptz NOT NULL DEFAULT now(),
    captured_at         timestamptz,
    updated_at          timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX payments_by_order ON payments.payments (order_id, created_at DESC);
CREATE INDEX payments_recent ON payments.payments (created_at DESC);
CREATE INDEX payments_captured ON payments.payments (captured_at) WHERE status = 'captured';

-- Money going back to a customer: to the card/UPI it came from, or to the wallet.
CREATE TABLE payments.refunds (
    id                 uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    order_id           uuid NOT NULL,
    payment_id         uuid REFERENCES payments.payments (id),  -- NULL for a wallet-paid order
    customer_id        uuid NOT NULL,
    amount_paise       bigint NOT NULL CHECK (amount_paise > 0),
    destination        text NOT NULL CHECK (destination IN ('source', 'wallet')),
    status             text NOT NULL DEFAULT 'pending' CHECK (status IN ('pending', 'processed', 'failed')),
    provider_refund_id text,
    reason             text NOT NULL DEFAULT '',
    attempts           integer NOT NULL DEFAULT 0,
    last_error         text NOT NULL DEFAULT '',
    created_at         timestamptz NOT NULL DEFAULT now(),
    processed_at       timestamptz
);
-- One full refund per order for now (partial refunds come with support, #27).
CREATE UNIQUE INDEX refunds_one_per_order ON payments.refunds (order_id);
CREATE INDEX refunds_pending ON payments.refunds (created_at) WHERE status = 'pending';

-- The in-app wallet. wallet_txns is the history; balance is kept beside it
-- for a quick, lockable read.
CREATE TABLE payments.wallets (
    customer_id   uuid PRIMARY KEY,
    balance_paise bigint NOT NULL DEFAULT 0 CHECK (balance_paise >= 0),
    updated_at    timestamptz NOT NULL DEFAULT now()
);
CREATE TABLE payments.wallet_txns (
    id                  bigserial PRIMARY KEY,
    customer_id         uuid NOT NULL,
    amount_paise        bigint NOT NULL CHECK (amount_paise <> 0),   -- + credit, - debit
    kind                text NOT NULL CHECK (kind IN ('refund', 'order_payment', 'adjustment')),
    order_id            uuid,
    note                text NOT NULL DEFAULT '',
    balance_after_paise bigint NOT NULL CHECK (balance_after_paise >= 0),
    created_at          timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX wallet_txns_by_customer ON payments.wallet_txns (customer_id, id DESC);
-- An order is paid from the wallet once, and refunded to it once.
CREATE UNIQUE INDEX wallet_txns_once ON payments.wallet_txns (kind, order_id) WHERE order_id IS NOT NULL AND kind <> 'adjustment';

-- The simulated gateway's own books (stand-in for the provider's dashboard
-- and settlement report until a real gateway is chosen).
CREATE TABLE payments.sim_gateway (
    provider_order_id   text PRIMARY KEY,
    amount_paise        bigint NOT NULL,
    return_url          text NOT NULL DEFAULT '',
    status              text NOT NULL DEFAULT 'created' CHECK (status IN ('created', 'captured', 'failed')),
    provider_payment_id text UNIQUE,
    method              text NOT NULL DEFAULT '',
    refunded_paise      bigint NOT NULL DEFAULT 0,
    created_at          timestamptz NOT NULL DEFAULT now(),
    captured_at         timestamptz
);
CREATE INDEX sim_gateway_captured ON payments.sim_gateway (captured_at) WHERE status = 'captured';

-- Daily reconciliation: our captured payments against the gateway's report.
CREATE TABLE payments.recon_runs (
    day           date PRIMARY KEY,                     -- Kolkata calendar day
    ran_at        timestamptz NOT NULL DEFAULT now(),
    ours_count    integer NOT NULL,
    ours_paise    bigint NOT NULL,
    theirs_count  integer NOT NULL,
    theirs_paise  bigint NOT NULL,
    matched       integer NOT NULL,
    mismatches    integer NOT NULL
);
CREATE TABLE payments.recon_items (
    day                 date NOT NULL REFERENCES payments.recon_runs (day) ON DELETE CASCADE,
    kind                text NOT NULL CHECK (kind IN ('missing_at_gateway', 'missing_here', 'amount_differs')),
    provider_payment_id text NOT NULL,
    order_id            uuid,
    ours_paise          bigint,
    theirs_paise        bigint,
    PRIMARY KEY (day, provider_payment_id)
);
