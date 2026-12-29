-- Restaurant teams (#44): managers, invites, and more than one outlet per owner.

ALTER TABLE identity.user_roles DROP CONSTRAINT user_roles_role_check;
ALTER TABLE identity.user_roles ADD CONSTRAINT user_roles_role_check
    CHECK (role IN ('customer', 'rider', 'restaurant_owner', 'restaurant_manager', 'restaurant_staff', 'restaurant_applicant', 'admin',
                    'staff_ops', 'staff_support', 'staff_catalog', 'staff_finance', 'staff_marketing'));

-- The team page asks "who works at these outlets?".
CREATE INDEX user_roles_scope ON identity.user_roles (scope_id) WHERE scope_id IS NOT NULL;

-- An owner's invitation to join one or more outlets. Only the hash of the
-- link's token is kept, so nobody can use an invite from a copy of this table.
CREATE TABLE identity.team_invites (
    id             uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    email          citext NOT NULL,
    role           text NOT NULL CHECK (role IN ('restaurant_manager', 'restaurant_staff')),
    restaurant_ids uuid[] NOT NULL CHECK (cardinality(restaurant_ids) BETWEEN 1 AND 50),
    invited_by     uuid NOT NULL REFERENCES identity.users (id) ON DELETE CASCADE,
    token_hash     bytea NOT NULL UNIQUE,
    created_at     timestamptz NOT NULL DEFAULT now(),
    expires_at     timestamptz NOT NULL,
    accepted_at    timestamptz,
    cancelled_at   timestamptz
);
CREATE INDEX team_invites_open ON identity.team_invites USING gin (restaurant_ids)
    WHERE accepted_at IS NULL AND cancelled_at IS NULL;
CREATE INDEX team_invites_by ON identity.team_invites (invited_by, created_at DESC);

-- An owner can apply again for another outlet: one application at a time,
-- instead of one per account ever.
ALTER TABLE catalog.applications DROP CONSTRAINT applications_user_id_key;
CREATE UNIQUE INDEX applications_one_open ON catalog.applications (user_id)
    WHERE status IN ('draft', 'submitted', 'changes_requested');
CREATE INDEX applications_user ON catalog.applications (user_id, created_at DESC);
