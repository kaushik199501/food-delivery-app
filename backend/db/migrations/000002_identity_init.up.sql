-- Identity service: users, roles and refresh tokens.
-- OTP codes, rate limits and lockouts live in Redis with a TTL, not here.
CREATE EXTENSION IF NOT EXISTS citext;

CREATE SCHEMA IF NOT EXISTS identity;

CREATE TABLE identity.users (
    id                uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    phone             text UNIQUE,                 -- E.164, customers and riders
    email             citext UNIQUE,               -- staff (restaurant, admin)
    password_hash     text,                        -- argon2id, staff only
    totp_secret_enc   bytea,                       -- AES-GCM encrypted TOTP secret
    totp_enabled      boolean NOT NULL DEFAULT false,
    full_name         text NOT NULL,
    date_of_birth     date,
    status            text NOT NULL DEFAULT 'active' CHECK (status IN ('active', 'disabled')),
    created_at        timestamptz NOT NULL DEFAULT now(),
    updated_at        timestamptz NOT NULL DEFAULT now(),
    CHECK (phone IS NOT NULL OR email IS NOT NULL)
);

-- One row per role a user holds. scope_id narrows a role to one object,
-- e.g. restaurant_owner of a single restaurant. NULL means not scoped.
CREATE TABLE identity.user_roles (
    user_id    uuid NOT NULL REFERENCES identity.users (id) ON DELETE CASCADE,
    role       text NOT NULL CHECK (role IN ('customer', 'rider', 'restaurant_owner', 'restaurant_staff', 'admin')),
    scope_id   uuid,
    created_at timestamptz NOT NULL DEFAULT now()
);

CREATE UNIQUE INDEX user_roles_unique
    ON identity.user_roles (user_id, role, coalesce(scope_id, '00000000-0000-0000-0000-000000000000'::uuid));

-- Refresh tokens rotate on every use. All tokens from one login share a
-- family; presenting a revoked token revokes the whole family (theft signal).
CREATE TABLE identity.refresh_tokens (
    id          uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    user_id     uuid NOT NULL REFERENCES identity.users (id) ON DELETE CASCADE,
    family_id   uuid NOT NULL,
    token_hash  bytea NOT NULL UNIQUE,
    app         text NOT NULL,
    expires_at  timestamptz NOT NULL,
    revoked_at  timestamptz,
    created_at  timestamptz NOT NULL DEFAULT now()
);

CREATE INDEX refresh_tokens_family ON identity.refresh_tokens (family_id) WHERE revoked_at IS NULL;
CREATE INDEX refresh_tokens_user ON identity.refresh_tokens (user_id);
