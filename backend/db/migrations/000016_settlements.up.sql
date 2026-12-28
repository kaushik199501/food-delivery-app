-- Settlements (#25): weekly restaurant payouts, commission invoices, GST and
-- TDS reports. The journal stays the source of truth; these tables add the
-- per-order detail a payout statement and a GST return need.

-- Finance settings (company details on invoices, TDS rates).
CREATE TABLE ledger.settings (
    key        text PRIMARY KEY,
    value      jsonb NOT NULL,
    updated_by uuid,
    updated_at timestamptz NOT NULL DEFAULT now()
);

-- One row per order (or adjustment) that moved a restaurant's payable,
-- written in the same transaction as its journal entry.
CREATE TABLE ledger.restaurant_lines (
    id                   bigserial PRIMARY KEY,
    restaurant_id        uuid NOT NULL,
    order_id             uuid NOT NULL,
    order_code           text NOT NULL DEFAULT '',
    kind                 text NOT NULL CHECK (kind IN ('sale', 'compensation', 'penalty')),
    at                   timestamptz NOT NULL,
    -- Food the restaurant sold, after the discount it funded (commission base, TDS base).
    food_paise           bigint NOT NULL DEFAULT 0,
    -- GST on the food that we pay for the restaurant under section 9(5).
    food_gst_paise       bigint NOT NULL DEFAULT 0,
    -- GST on our delivery and platform fees (our own supply, 18%).
    fees_gst_paise       bigint NOT NULL DEFAULT 0,
    commission_paise     bigint NOT NULL DEFAULT 0,
    commission_gst_paise bigint NOT NULL DEFAULT 0,
    -- What this line added to (or, negative, took from) the restaurant's payable.
    net_paise            bigint NOT NULL,
    payout_id            uuid,
    UNIQUE (kind, order_id)
);

-- Unsettled lines per restaurant, for the payout run and "next payout".
CREATE INDEX restaurant_lines_open ON ledger.restaurant_lines (restaurant_id, at) WHERE payout_id IS NULL;
CREATE INDEX restaurant_lines_payout ON ledger.restaurant_lines (payout_id) WHERE payout_id IS NOT NULL;
-- Exports and the GST summary are by date.
CREATE INDEX restaurant_lines_at ON ledger.restaurant_lines (at);

CREATE TABLE ledger.payouts (
    id                   uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    restaurant_id        uuid NOT NULL,
    -- The week (Monday to Sunday, India time). Lines carried from earlier
    -- weeks (when a week came to nothing) are included too.
    period_start         date NOT NULL,
    period_end           date NOT NULL,
    orders               integer NOT NULL,
    food_paise           bigint NOT NULL,
    food_gst_paise       bigint NOT NULL,
    commission_paise     bigint NOT NULL,
    commission_gst_paise bigint NOT NULL,
    adjustments_paise    bigint NOT NULL, -- compensation less penalties
    net_paise            bigint NOT NULL, -- sum of the lines
    tds_paise            bigint NOT NULL,
    tcs_paise            bigint NOT NULL,
    pay_paise            bigint NOT NULL CHECK (pay_paise > 0),
    status               text NOT NULL DEFAULT 'ready' CHECK (status IN ('ready', 'sending', 'paid', 'failed')),
    reference            text NOT NULL DEFAULT '', -- bank UTR
    failure              text NOT NULL DEFAULT '',
    attempts             integer NOT NULL DEFAULT 0,
    paid_at              timestamptz,
    invoice_no           text NOT NULL UNIQUE,
    invoice_date         date NOT NULL,
    -- Restaurant name, GSTIN, PAN, bank and commission rate when the payout was made.
    billing              jsonb NOT NULL DEFAULT '{}',
    created_at           timestamptz NOT NULL DEFAULT now(),
    UNIQUE (restaurant_id, period_start)
);

CREATE INDEX payouts_period ON ledger.payouts (period_start DESC, status);
CREATE INDEX payouts_restaurant ON ledger.payouts (restaurant_id, period_start DESC);
-- Exports by payout date.
CREATE INDEX payouts_invoice_date ON ledger.payouts (invoice_date);

-- Weeks already run, so the scheduler runs each week once.
CREATE TABLE ledger.payout_runs (
    period_start date PRIMARY KEY,
    payouts      integer NOT NULL,
    run_by       uuid,
    created_at   timestamptz NOT NULL DEFAULT now()
);

-- Commission invoice numbers: one gapless series per financial year.
CREATE TABLE ledger.invoice_counters (
    fy   text PRIMARY KEY, -- e.g. 2627 for April 2026 to March 2027
    last integer NOT NULL
);

-- Lines for orders booked before this migration, from their journal entries.
-- GST on food is estimated at 5% of the food (exact from now on).
INSERT INTO ledger.restaurant_lines (restaurant_id, order_id, order_code, kind, at, food_paise, food_gst_paise, commission_paise, commission_gst_paise, net_paise)
SELECT a.owner_id, e.order_id, regexp_replace(e.memo, '^.* ', ''),
       CASE e.kind WHEN 'order_delivered' THEN 'sale' WHEN 'restaurant_compensation' THEN 'compensation' ELSE 'penalty' END,
       e.created_at,
       CASE WHEN e.kind = 'order_delivered' THEN -p.amount_paise + coalesce(c.commission, 0) + round(coalesce(c.commission, 0) * 0.18)::bigint ELSE 0 END,
       CASE WHEN e.kind = 'order_delivered' THEN round((-p.amount_paise + coalesce(c.commission, 0) * 1.18) * 0.05)::bigint ELSE 0 END,
       CASE WHEN e.kind = 'order_delivered' THEN coalesce(c.commission, 0) ELSE 0 END,
       CASE WHEN e.kind = 'order_delivered' THEN round(coalesce(c.commission, 0) * 0.18)::bigint ELSE 0 END,
       -p.amount_paise
FROM ledger.entries e
JOIN ledger.postings p ON p.entry_id = e.id
JOIN ledger.accounts a ON a.id = p.account_id AND a.owner_type = 'restaurant'
LEFT JOIN LATERAL (
    SELECT -sum(p2.amount_paise) AS commission
    FROM ledger.postings p2 JOIN ledger.accounts a2 ON a2.id = p2.account_id
    WHERE p2.entry_id = e.id AND a2.code = 'platform:commission'
) c ON true
WHERE e.kind IN ('order_delivered', 'restaurant_compensation', 'restaurant_penalty')
ON CONFLICT DO NOTHING;

-- Settlements look up a restaurant's approved application (GSTIN, PAN, bank, commission).
CREATE INDEX applications_restaurant ON catalog.applications (restaurant_id) WHERE restaurant_id IS NOT NULL;
