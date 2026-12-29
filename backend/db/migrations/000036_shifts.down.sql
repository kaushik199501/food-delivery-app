ALTER TABLE orders.orders DROP COLUMN zone_id;
ALTER TABLE dispatch.jobs DROP COLUMN extra_reason, DROP COLUMN extra_paise, DROP COLUMN zone_id;
DROP TABLE dispatch.boosts, dispatch.shift_bookings, dispatch.shifts;
