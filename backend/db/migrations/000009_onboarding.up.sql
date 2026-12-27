-- Restaurant onboarding (#18).

-- Someone who signed up to list a restaurant and is still being checked.
-- Holds no access to any restaurant until an admin approves them.
ALTER TABLE identity.user_roles DROP CONSTRAINT user_roles_role_check;
ALTER TABLE identity.user_roles ADD CONSTRAINT user_roles_role_check
    CHECK (role IN ('customer', 'rider', 'restaurant_owner', 'restaurant_staff', 'restaurant_applicant', 'admin'));

CREATE TABLE catalog.applications (
    id                  uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    user_id             uuid NOT NULL UNIQUE,          -- identity.users, one application per account
    status              text NOT NULL DEFAULT 'draft'
                        CHECK (status IN ('draft', 'submitted', 'changes_requested', 'approved', 'rejected')),
    -- Outlet
    outlet_name         text NOT NULL DEFAULT '',
    contact_phone       text NOT NULL DEFAULT '',
    address             text NOT NULL DEFAULT '',
    area                text NOT NULL DEFAULT '',
    location            geography(Point, 4326),
    cuisines            text[] NOT NULL DEFAULT '{}',
    avg_cost_for_two_paise bigint NOT NULL DEFAULT 0 CHECK (avg_cost_for_two_paise >= 0),
    is_pure_veg         boolean NOT NULL DEFAULT false,
    -- Legal
    fssai_number        text NOT NULL DEFAULT '',
    gstin               text NOT NULL DEFAULT '',      -- optional: small kitchens may be below the GST limit
    pan                 text NOT NULL DEFAULT '',
    legal_name          text NOT NULL DEFAULT '',      -- name on PAN
    -- Bank (account number sealed with KYC_ENCRYPTION_KEY; last 4 shown to people)
    bank_holder_name    text NOT NULL DEFAULT '',
    bank_account_enc    bytea,
    bank_account_last4  text NOT NULL DEFAULT '',
    bank_ifsc           text NOT NULL DEFAULT '',
    -- Uploaded documents: {"fssai_licence": {"key": ..., "type": ..., "size": ..., "name": ...}, ...}
    documents           jsonb NOT NULL DEFAULT '{}',
    -- Results from the verification providers (simulated for now)
    checks              jsonb NOT NULL DEFAULT '{}',
    -- Agreement
    contract_version    text NOT NULL DEFAULT '',
    commission_bps      integer,
    accepted_at         timestamptz,
    accepted_ip         text NOT NULL DEFAULT '',
    -- Review
    submitted_at        timestamptz,
    reviewed_by         uuid,
    reviewed_at         timestamptz,
    decision_reason     text NOT NULL DEFAULT '',
    restaurant_id       uuid REFERENCES catalog.restaurants (id),
    role_granted        boolean NOT NULL DEFAULT false,
    created_at          timestamptz NOT NULL DEFAULT now(),
    updated_at          timestamptz NOT NULL DEFAULT now()
);

-- The admin queue lists by status, oldest submission first.
CREATE INDEX applications_queue ON catalog.applications (status, submitted_at, id);
