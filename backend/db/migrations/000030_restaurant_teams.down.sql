DROP INDEX catalog.applications_user;
DROP INDEX catalog.applications_one_open;
-- Keep each account's newest application, as before.
DELETE FROM catalog.applications a USING catalog.applications b
WHERE a.user_id = b.user_id AND (a.created_at, a.id) < (b.created_at, b.id);
ALTER TABLE catalog.applications ADD CONSTRAINT applications_user_id_key UNIQUE (user_id);
DROP TABLE identity.team_invites;
DROP INDEX identity.user_roles_scope;
DELETE FROM identity.user_roles WHERE role = 'restaurant_manager';
ALTER TABLE identity.user_roles DROP CONSTRAINT user_roles_role_check;
ALTER TABLE identity.user_roles ADD CONSTRAINT user_roles_role_check
    CHECK (role IN ('customer', 'rider', 'restaurant_owner', 'restaurant_staff', 'restaurant_applicant', 'admin',
                    'staff_ops', 'staff_support', 'staff_catalog', 'staff_finance', 'staff_marketing'));
