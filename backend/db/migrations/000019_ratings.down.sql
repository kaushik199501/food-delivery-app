DELETE FROM payments.wallet_txns WHERE kind = 'tip';
ALTER TABLE payments.wallet_txns DROP CONSTRAINT IF EXISTS wallet_txns_kind_check;
ALTER TABLE payments.wallet_txns ADD CONSTRAINT wallet_txns_kind_check CHECK (kind IN ('refund', 'support_refund', 'order_payment', 'adjustment'));

DELETE FROM payments.refunds WHERE kind = 'tip';
ALTER TABLE payments.refunds DROP CONSTRAINT IF EXISTS refunds_kind_check;
ALTER TABLE payments.refunds ADD CONSTRAINT refunds_kind_check CHECK (kind IN ('order', 'support'));

DELETE FROM payments.payments WHERE purpose = 'tip';
ALTER TABLE payments.payments DROP COLUMN purpose;

DROP TABLE orders.tips;
DROP TABLE orders.ratings;
