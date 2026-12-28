DELETE FROM ledger.restaurant_lines WHERE kind IN ('complaint', 'complaint_waived');
ALTER TABLE ledger.restaurant_lines DROP CONSTRAINT IF EXISTS restaurant_lines_kind_check;
ALTER TABLE ledger.restaurant_lines ADD CONSTRAINT restaurant_lines_kind_check CHECK (kind IN ('sale', 'compensation', 'penalty'));

DELETE FROM payments.wallet_txns WHERE kind = 'support_refund';
ALTER TABLE payments.wallet_txns DROP CONSTRAINT IF EXISTS wallet_txns_kind_check;
ALTER TABLE payments.wallet_txns ADD CONSTRAINT wallet_txns_kind_check CHECK (kind IN ('refund', 'order_payment', 'adjustment'));

DELETE FROM payments.refunds WHERE kind = 'support';
DROP INDEX payments.refunds_once;
ALTER TABLE payments.refunds DROP COLUMN kind;
CREATE UNIQUE INDEX refunds_one_per_order ON payments.refunds (order_id);

DROP TABLE orders.tickets;
