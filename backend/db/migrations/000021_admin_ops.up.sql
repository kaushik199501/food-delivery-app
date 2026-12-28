-- Admin operations (#30): staff roles per area, and an audit log of every
-- change staff make.

ALTER TABLE identity.user_roles DROP CONSTRAINT user_roles_role_check;
ALTER TABLE identity.user_roles ADD CONSTRAINT user_roles_role_check
    CHECK (role IN ('customer', 'rider', 'restaurant_owner', 'restaurant_staff', 'restaurant_applicant', 'admin',
                    'staff_ops', 'staff_support', 'staff_catalog', 'staff_finance', 'staff_marketing'));

-- Every service writes here (one database, schema per service); identity
-- serves it to admins. Append-only: nothing updates or deletes rows.
CREATE SCHEMA IF NOT EXISTS audit;

CREATE TABLE audit.events (
    id        bigserial PRIMARY KEY,
    at        timestamptz NOT NULL DEFAULT now(),
    actor_id  uuid NOT NULL,
    roles     text[] NOT NULL,
    service   text NOT NULL,
    method    text NOT NULL,
    path      text NOT NULL,
    status    integer NOT NULL,
    body      jsonb,
    ip        text NOT NULL DEFAULT ''
);

CREATE INDEX audit_events_at ON audit.events (at DESC);
CREATE INDEX audit_events_actor ON audit.events (actor_id, at DESC);

CREATE FUNCTION audit.append_only() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    RAISE EXCEPTION 'audit.events is append-only';
END $$;

CREATE TRIGGER events_append_only BEFORE UPDATE OR DELETE ON audit.events
    FOR EACH ROW EXECUTE FUNCTION audit.append_only();

-- The admin live map lists open trips.
CREATE INDEX jobs_open ON dispatch.jobs (created_at) WHERE status IN ('searching', 'assigned');

-- Incident switch (#30): a fee ops can add to every order in a zone during
-- rain or a rush, on top of pausing it or adding minutes to its ETAs.
ALTER TABLE catalog.zones
    ADD COLUMN extra_fee_paise integer NOT NULL DEFAULT 0 CHECK (extra_fee_paise BETWEEN 0 AND 10000),
    -- A reason is needed for extra minutes or an extra fee, and only then.
    DROP CONSTRAINT zones_delay_has_reason,
    ADD CONSTRAINT zones_incident_has_reason CHECK ((delay_minutes = 0 AND extra_fee_paise = 0) = (delay_reason = ''));

-- A rider ops took a trip from isn't offered it again.
ALTER TABLE dispatch.offers DROP CONSTRAINT offers_status_check;
ALTER TABLE dispatch.offers ADD CONSTRAINT offers_status_check
    CHECK (status IN ('offered', 'accepted', 'declined', 'expired', 'lost', 'reassigned'));
