UPDATE dispatch.offers SET status = 'lost' WHERE status = 'reassigned';
ALTER TABLE dispatch.offers DROP CONSTRAINT offers_status_check;
ALTER TABLE dispatch.offers ADD CONSTRAINT offers_status_check CHECK (status IN ('offered', 'accepted', 'declined', 'expired', 'lost'));
ALTER TABLE catalog.zones DROP CONSTRAINT IF EXISTS zones_incident_has_reason, DROP CONSTRAINT IF EXISTS zones_delay_has_reason;
UPDATE catalog.zones SET delay_reason = '' WHERE delay_minutes = 0;
ALTER TABLE catalog.zones DROP COLUMN IF EXISTS extra_fee_paise,
    ADD CONSTRAINT zones_delay_has_reason CHECK ((delay_minutes = 0) = (delay_reason = ''));
DROP INDEX IF EXISTS dispatch.jobs_open;
DROP SCHEMA IF EXISTS audit CASCADE;
DELETE FROM identity.user_roles WHERE role LIKE 'staff\_%';
ALTER TABLE identity.user_roles DROP CONSTRAINT user_roles_role_check;
ALTER TABLE identity.user_roles ADD CONSTRAINT user_roles_role_check
    CHECK (role IN ('customer', 'rider', 'restaurant_owner', 'restaurant_staff', 'restaurant_applicant', 'admin'));
