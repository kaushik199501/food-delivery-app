-- Platform (#31): feature flags, privacy records under the DPDP Act.

-- Feature flags, served by catalog at GET /v1/flags. A flag is on for a
-- person when it is enabled, their zone is listed (or none are), their group
-- is listed (or none are) and they fall inside the rollout percentage.
CREATE TABLE catalog.flags (
    key         text PRIMARY KEY CHECK (key ~ '^[a-z][a-z0-9_]{1,48}$'),
    description text NOT NULL DEFAULT '',
    enabled     boolean NOT NULL DEFAULT false,
    zones       uuid[] NOT NULL DEFAULT '{}',
    groups      text[] NOT NULL DEFAULT '{}' CHECK (groups <@ ARRAY['guest', 'customer', 'rider', 'restaurant', 'staff']),
    percent     smallint NOT NULL DEFAULT 100 CHECK (percent BETWEEN 0 AND 100),
    updated_at  timestamptz NOT NULL DEFAULT now(),
    updated_by  uuid
);
INSERT INTO catalog.flags (key, description, enabled) VALUES
    ('tips', 'Customers can tip the rider after delivery', true);

-- Privacy records shared by every service (one database, one schema).
CREATE SCHEMA IF NOT EXISTS privacy;

-- Consent history: one row per agreement or change of mind, never edited.
CREATE TABLE privacy.consents (
    id       bigserial PRIMARY KEY,
    user_id  uuid NOT NULL,
    purpose  text NOT NULL CHECK (purpose IN ('terms', 'privacy', 'marketing_push', 'marketing_sms', 'marketing_whatsapp', 'marketing_email')),
    granted  boolean NOT NULL,
    version  text NOT NULL DEFAULT '',     -- policy version for terms/privacy
    source   text NOT NULL DEFAULT '',     -- app or service that recorded it
    at       timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX consents_user ON privacy.consents (user_id, at DESC);

-- Account deletions. Identity erases its own data at once and adds a row;
-- each other service erases its part in a worker and records a step.
CREATE TABLE privacy.erasures (
    user_id       uuid PRIMARY KEY,
    requested_at  timestamptz NOT NULL DEFAULT now(),
    wallet_paise  bigint NOT NULL DEFAULT 0      -- balance the person gave up
);
CREATE TABLE privacy.erasure_steps (
    user_id  uuid NOT NULL REFERENCES privacy.erasures (user_id),
    service  text NOT NULL,
    done_at  timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (user_id, service)
);

-- Personal data breaches: what happened and when the Board and the people
-- affected were told (DPDP Rules: without delay, full report within 72 h).
CREATE TABLE privacy.breaches (
    id                 uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    title              text NOT NULL CHECK (length(title) BETWEEN 3 AND 200),
    description        text NOT NULL DEFAULT '',
    data_kinds         text[] NOT NULL DEFAULT '{}',
    people_affected    integer NOT NULL DEFAULT 0 CHECK (people_affected >= 0),
    detected_at        timestamptz NOT NULL,
    board_notified_at  timestamptz,
    people_notified_at timestamptz,
    actions            text NOT NULL DEFAULT '',
    status             text NOT NULL DEFAULT 'open' CHECK (status IN ('open', 'closed')),
    created_by         uuid NOT NULL,
    created_at         timestamptz NOT NULL DEFAULT now(),
    updated_at         timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX breaches_detected ON privacy.breaches (detected_at DESC);

-- A deleted account keeps its id (orders and the ledger point at it) but no
-- personal data.
ALTER TABLE identity.users DROP CONSTRAINT users_status_check;
ALTER TABLE identity.users ADD CONSTRAINT users_status_check CHECK (status IN ('active', 'disabled', 'deleted'));
ALTER TABLE identity.users DROP CONSTRAINT users_check;
ALTER TABLE identity.users ADD CONSTRAINT users_check CHECK (phone IS NOT NULL OR email IS NOT NULL OR status = 'deleted');

ALTER TABLE payments.wallet_txns DROP CONSTRAINT wallet_txns_kind_check;
ALTER TABLE payments.wallet_txns ADD CONSTRAINT wallet_txns_kind_check CHECK (kind IN ('refund', 'support_refund', 'order_payment', 'tip', 'adjustment', 'forfeit'));
