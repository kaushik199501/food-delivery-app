-- Referral programme (#41): each customer's code, and who joined with it.
CREATE TABLE orders.referral_codes (
    customer_id uuid PRIMARY KEY,
    code        text NOT NULL UNIQUE,
    created_at  timestamptz NOT NULL DEFAULT now()
);

-- One row per friend, so a person can use one code ever. The rewards are
-- copied from the rules when the code is used. id is the friend's credit
-- and bonus_id the referrer's, in the wallet and the ledger.
CREATE TABLE orders.referrals (
    friend_id           uuid PRIMARY KEY,
    referrer_id         uuid NOT NULL CHECK (referrer_id <> friend_id),
    id                  uuid NOT NULL UNIQUE DEFAULT gen_random_uuid(),
    bonus_id            uuid NOT NULL UNIQUE DEFAULT gen_random_uuid(),
    friend_paise        bigint NOT NULL CHECK (friend_paise >= 0),
    referrer_paise      bigint NOT NULL CHECK (referrer_paise >= 0),
    min_order_paise     bigint NOT NULL CHECK (min_order_paise >= 0),
    status              text NOT NULL DEFAULT 'waiting' CHECK (status IN ('waiting', 'rewarded', 'refused')),
    refused_for         text NOT NULL DEFAULT '',
    -- What the referrer really got: 0 once they passed the monthly limit.
    referrer_got_paise  bigint NOT NULL DEFAULT 0,
    order_id            uuid REFERENCES orders.orders (id),
    expires_at          timestamptz NOT NULL,
    created_at          timestamptz NOT NULL DEFAULT now(),
    decided_at          timestamptz,
    decided_by          uuid
);
CREATE INDEX referrals_by_referrer ON orders.referrals (referrer_id, created_at DESC);
CREATE INDEX referrals_refused ON orders.referrals (decided_at DESC) WHERE status = 'refused';
CREATE INDEX referrals_by_month ON orders.referrals (created_at);

-- Gift cards (#42). The code itself is never stored: code_hash finds a card,
-- and the buyer's copy is worked out again from the id and a server secret.
CREATE TABLE orders.gift_cards (
    id              uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    buyer_id        uuid NOT NULL,
    amount_paise    bigint NOT NULL CHECK (amount_paise > 0),
    to_name         text NOT NULL DEFAULT '',
    from_name       text NOT NULL DEFAULT '',
    message         text NOT NULL DEFAULT '' CHECK (char_length(message) <= 200),
    status          text NOT NULL DEFAULT 'pending' CHECK (status IN ('pending', 'active', 'redeemed', 'cancelled', 'expired')),
    code_hash       bytea NOT NULL UNIQUE,
    idempotency_key text NOT NULL,
    paid_at         timestamptz,
    expires_at      timestamptz,
    redeemed_by     uuid,
    closed_at       timestamptz,      -- redeemed, cancelled or expired
    reminded_at     timestamptz,
    created_at      timestamptz NOT NULL DEFAULT now(),
    CHECK (status = 'pending' OR (paid_at IS NOT NULL AND expires_at > paid_at)),
    CHECK (status <> 'redeemed' OR redeemed_by IS NOT NULL),
    UNIQUE (buyer_id, idempotency_key)
);
CREATE INDEX gift_cards_by_buyer ON orders.gift_cards (buyer_id, created_at DESC);
CREATE INDEX gift_cards_newest ON orders.gift_cards (created_at DESC) WHERE status <> 'pending';
CREATE INDEX gift_cards_to_expire ON orders.gift_cards (expires_at) WHERE status = 'active';
CREATE INDEX gift_cards_redeemed_by ON orders.gift_cards (redeemed_by) WHERE redeemed_by IS NOT NULL;

ALTER TABLE payments.payments DROP CONSTRAINT payments_purpose_check,
    ADD CONSTRAINT payments_purpose_check CHECK (purpose IN ('order', 'tip', 'membership', 'gift_card'));
ALTER TABLE payments.refunds DROP CONSTRAINT refunds_kind_check,
    ADD CONSTRAINT refunds_kind_check CHECK (kind IN ('order', 'support', 'tip', 'membership', 'gift_card'));
ALTER TABLE payments.wallet_txns DROP CONSTRAINT wallet_txns_kind_check,
    ADD CONSTRAINT wallet_txns_kind_check CHECK (kind IN
        ('refund', 'support_refund', 'order_payment', 'tip', 'adjustment', 'forfeit', 'membership', 'membership_refund',
         'referral', 'gift_card'));
