ALTER TABLE ledger.payouts DROP COLUMN ads_paise, DROP COLUMN ads_gst_paise;
ALTER TABLE ledger.restaurant_lines DROP CONSTRAINT restaurant_lines_kind_check;
-- NOT VALID: ad lines already booked stay as they are.
ALTER TABLE ledger.restaurant_lines ADD CONSTRAINT restaurant_lines_kind_check
    CHECK (kind IN ('sale', 'compensation', 'penalty', 'complaint', 'complaint_waived')) NOT VALID;
DROP TABLE catalog.ad_clicks;
DROP TABLE catalog.ad_days;
DROP TABLE catalog.ad_campaigns;
DROP TABLE catalog.settings;
