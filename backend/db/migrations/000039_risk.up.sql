-- Fraud checks (#53). The rules only point; a person decides who is limited or blocked.

-- Which accounts ordered from which phone or browser. device_id is a random or hashed id, not a hardware number.
CREATE TABLE orders.devices (
    device_id   text        NOT NULL CHECK (length(device_id) BETWEEN 16 AND 64),
    customer_id uuid        NOT NULL,
    first_at    timestamptz NOT NULL DEFAULT now(),
    last_at     timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (device_id, customer_id)
);
CREATE INDEX devices_by_customer ON orders.devices (customer_id);
CREATE INDEX devices_recent ON orders.devices (last_at);

-- limited: no coupons, invite rewards or automatic refunds. blocked: can't sign in or order.
CREATE TABLE orders.risk_accounts (
    customer_id uuid PRIMARY KEY,
    state       text        NOT NULL CHECK (state IN ('limited', 'blocked')),
    note        text        NOT NULL DEFAULT '',
    decided_by  uuid,
    decided_at  timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX risk_accounts_recent ON orders.risk_accounts (decided_at DESC);

-- What the rules found, for a person to look at. key names the thing (a phone, a door, a customer),
-- so the same finding is one case; a closed case opens again only when it has grown.
CREATE TABLE orders.risk_cases (
    id         uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    key        text        NOT NULL UNIQUE,
    kind       text        NOT NULL CHECK (kind IN ('shared_phone', 'coupon_door', 'refunds')),
    accounts   uuid[]      NOT NULL,
    strength   integer     NOT NULL,
    detail     jsonb       NOT NULL DEFAULT '{}',
    status     text        NOT NULL DEFAULT 'open' CHECK (status IN ('open', 'closed')),
    note       text        NOT NULL DEFAULT '',
    opened_at  timestamptz NOT NULL DEFAULT now(),
    decided_by uuid,
    decided_at timestamptz
);
CREATE INDEX risk_cases_queue ON orders.risk_cases (status, opened_at DESC, id);
CREATE INDEX risk_cases_accounts ON orders.risk_cases USING gin (accounts);

CREATE INDEX tickets_customer_recent ON orders.tickets (customer_id, created_at DESC);

-- Riders whose position looked false: a fake GPS app, or jumps no vehicle can make.
CREATE TABLE dispatch.risk_cases (
    id         uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    rider_id   uuid        NOT NULL,
    mocked     integer     NOT NULL DEFAULT 0,
    jumps      integer     NOT NULL DEFAULT 0,
    worst_kmh  integer     NOT NULL DEFAULT 0,
    first_at   timestamptz NOT NULL DEFAULT now(),
    last_at    timestamptz NOT NULL DEFAULT now(),
    status     text        NOT NULL DEFAULT 'open' CHECK (status IN ('open', 'closed')),
    note       text        NOT NULL DEFAULT '',
    decided_by uuid,
    decided_at timestamptz
);
CREATE UNIQUE INDEX risk_cases_one_open ON dispatch.risk_cases (rider_id) WHERE status = 'open';
CREATE INDEX risk_cases_queue ON dispatch.risk_cases (status, last_at DESC);
