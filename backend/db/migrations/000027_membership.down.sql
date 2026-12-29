DELETE FROM payments.refunds WHERE kind = 'membership';
DELETE FROM payments.payments WHERE purpose = 'membership';
UPDATE payments.wallet_txns SET kind = 'adjustment' WHERE kind IN ('membership', 'membership_refund');
ALTER TABLE payments.wallet_txns DROP CONSTRAINT wallet_txns_kind_check,
    ADD CONSTRAINT wallet_txns_kind_check CHECK (kind IN ('refund', 'support_refund', 'order_payment', 'tip', 'adjustment', 'forfeit'));
ALTER TABLE payments.refunds DROP CONSTRAINT refunds_kind_check,
    ADD CONSTRAINT refunds_kind_check CHECK (kind IN ('order', 'support', 'tip'));
ALTER TABLE payments.payments DROP CONSTRAINT payments_purpose_check,
    ADD CONSTRAINT payments_purpose_check CHECK (purpose IN ('order', 'tip'));

ALTER TABLE orders.orders
    DROP COLUMN membership_id,
    DROP COLUMN member_saving_paise,
    DROP COLUMN delivery_discount_paise;
DROP TABLE orders.memberships;
DROP TABLE orders.member_plans;
