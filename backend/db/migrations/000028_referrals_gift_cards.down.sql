ALTER TABLE payments.wallet_txns DROP CONSTRAINT wallet_txns_kind_check,
    ADD CONSTRAINT wallet_txns_kind_check CHECK (kind IN
        ('refund', 'support_refund', 'order_payment', 'tip', 'adjustment', 'forfeit', 'membership', 'membership_refund')) NOT VALID;
ALTER TABLE payments.refunds DROP CONSTRAINT refunds_kind_check,
    ADD CONSTRAINT refunds_kind_check CHECK (kind IN ('order', 'support', 'tip', 'membership')) NOT VALID;
ALTER TABLE payments.payments DROP CONSTRAINT payments_purpose_check,
    ADD CONSTRAINT payments_purpose_check CHECK (purpose IN ('order', 'tip', 'membership')) NOT VALID;
DROP TABLE orders.gift_cards;
DROP TABLE orders.referrals;
DROP TABLE orders.referral_codes;
