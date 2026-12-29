-- Riders are paid every Monday, can withdraw sooner for a small fee, and can
-- take a small advance that later pay covers (#52).
CREATE TABLE ledger.rider_payouts (
    id           uuid PRIMARY KEY,                    -- made by the app, so a repeated tap is one payout
    rider_id     uuid        NOT NULL,
    kind         text        NOT NULL CHECK (kind IN ('weekly', 'instant', 'advance')),
    amount_paise bigint      NOT NULL CHECK (amount_paise > 0),          -- off what we owe (or lent, for an advance)
    fee_paise    bigint      NOT NULL DEFAULT 0 CHECK (fee_paise >= 0),  -- GST included
    pay_paise    bigint      NOT NULL CHECK (pay_paise > 0),             -- what reaches the bank
    status       text        NOT NULL DEFAULT 'sending' CHECK (status IN ('sending', 'paid', 'failed')),
    reference    text        NOT NULL DEFAULT '',     -- bank UTR
    failure      text        NOT NULL DEFAULT '',
    bank_last4   text        NOT NULL DEFAULT '',
    period_start date,                                -- weekly only: the Monday it was paid on
    created_at   timestamptz NOT NULL DEFAULT now(),
    tried_at     timestamptz,
    paid_at      timestamptz,
    CHECK (pay_paise = amount_paise - fee_paise)
);
CREATE INDEX rider_payouts_rider ON ledger.rider_payouts (rider_id, created_at DESC);
CREATE INDEX rider_payouts_created ON ledger.rider_payouts (created_at DESC);
CREATE INDEX rider_payouts_sending ON ledger.rider_payouts (created_at) WHERE status = 'sending';
-- A rider is paid once a week, however often the run is repeated.
CREATE UNIQUE INDEX rider_payouts_week ON ledger.rider_payouts (rider_id, period_start) WHERE kind = 'weekly' AND status <> 'failed';

CREATE TABLE ledger.rider_runs (
    period_start date PRIMARY KEY,
    payouts      integer     NOT NULL,
    created_at   timestamptz NOT NULL DEFAULT now()
);
