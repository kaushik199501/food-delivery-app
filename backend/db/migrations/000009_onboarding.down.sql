DROP TABLE IF EXISTS catalog.applications;
DELETE FROM identity.user_roles WHERE role = 'restaurant_applicant';
ALTER TABLE identity.user_roles DROP CONSTRAINT user_roles_role_check;
ALTER TABLE identity.user_roles ADD CONSTRAINT user_roles_role_check
    CHECK (role IN ('customer', 'rider', 'restaurant_owner', 'restaurant_staff', 'admin'));
