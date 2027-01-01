ALTER TABLE payments.wallet_txns DROP CONSTRAINT wallet_txns_kind_check,
    ADD CONSTRAINT wallet_txns_kind_check CHECK (kind IN
        ('refund', 'support_refund', 'order_payment', 'tip', 'adjustment', 'forfeit', 'membership', 'membership_refund',
         'referral', 'gift_card')) NOT VALID;
ALTER TABLE payments.refunds DROP CONSTRAINT refunds_kind_check,
    ADD CONSTRAINT refunds_kind_check CHECK (kind IN ('order', 'support', 'tip', 'membership', 'gift_card')) NOT VALID;
ALTER TABLE payments.payments DROP CONSTRAINT payments_purpose_check,
    ADD CONSTRAINT payments_purpose_check CHECK (purpose IN ('order', 'tip', 'membership', 'gift_card')) NOT VALID;
ALTER TABLE orders.order_items DROP CONSTRAINT order_items_quantity_check,
    ADD CONSTRAINT order_items_quantity_check CHECK (quantity BETWEEN 1 AND 50) NOT VALID;
ALTER TABLE orders.orders DROP COLUMN party_id, DROP CONSTRAINT orders_fulfilment_check,
    ADD CONSTRAINT orders_fulfilment_check CHECK (fulfilment IN ('delivery', 'pickup')) NOT VALID;
DROP TABLE orders.parties;
DROP TABLE orders.party_settings;
