-- Sponsored listings (#46): a restaurant pays per click for a labelled place
-- on the home screen and in search.

CREATE TABLE catalog.settings (
    key        text PRIMARY KEY,
    value      jsonb NOT NULL,
    updated_by uuid,
    updated_at timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE catalog.ad_campaigns (
    id                 uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    restaurant_id      uuid NOT NULL REFERENCES catalog.restaurants (id),
    bid_paise          bigint NOT NULL CHECK (bid_paise > 0),          -- most for one click, before GST
    daily_budget_paise bigint NOT NULL CHECK (daily_budget_paise >= bid_paise),
    in_home            boolean NOT NULL,
    in_search          boolean NOT NULL,
    starts_on          date NOT NULL,                                  -- days in India
    ends_on            date,                                           -- last day; empty = until stopped
    status             text NOT NULL DEFAULT 'review' CHECK (status IN ('review', 'running', 'paused', 'rejected', 'stopped', 'ended')),
    note               text NOT NULL DEFAULT '',                       -- why our team said no or stopped it
    created_by         uuid,
    decided_by         uuid,
    decided_at         timestamptz,
    created_at         timestamptz NOT NULL DEFAULT now(),
    updated_at         timestamptz NOT NULL DEFAULT now(),
    CHECK (in_home OR in_search),
    CHECK (ends_on IS NULL OR ends_on >= starts_on)
);
-- One ad at a time per outlet.
CREATE UNIQUE INDEX ad_campaigns_open ON catalog.ad_campaigns (restaurant_id) WHERE status IN ('review', 'running', 'paused');
CREATE INDEX ad_campaigns_restaurant ON catalog.ad_campaigns (restaurant_id, created_at DESC);
CREATE INDEX ad_campaigns_status ON catalog.ad_campaigns (status, created_at DESC);

-- One row per campaign and day in India: the results, and what the ledger bills.
CREATE TABLE catalog.ad_days (
    campaign_id uuid NOT NULL REFERENCES catalog.ad_campaigns (id),
    day         date NOT NULL,
    shown       bigint NOT NULL DEFAULT 0,
    clicks      integer NOT NULL DEFAULT 0, -- charged ones
    spend_paise bigint NOT NULL DEFAULT 0,  -- before GST
    orders      integer NOT NULL DEFAULT 0,
    sales_paise bigint NOT NULL DEFAULT 0,
    billed_at   timestamptz,
    PRIMARY KEY (campaign_id, day)
);
CREATE INDEX ad_days_unbilled ON catalog.ad_days (day) WHERE billed_at IS NULL AND spend_paise > 0;

-- Each click, kept 90 days. Visitor and address are keyed hashes.
CREATE TABLE catalog.ad_clicks (
    id            bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    campaign_id   uuid NOT NULL REFERENCES catalog.ad_campaigns (id),
    restaurant_id uuid NOT NULL,
    placement     text NOT NULL CHECK (placement IN ('home', 'search')),
    visitor       bytea NOT NULL,
    address       bytea NOT NULL,
    user_id       uuid,
    price_paise   bigint NOT NULL, -- 0 = a repeat or over the budget: free
    order_id      uuid,            -- the order that followed within a day
    day           date NOT NULL,
    created_at    timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX ad_clicks_visitor ON catalog.ad_clicks (campaign_id, visitor, created_at DESC);
CREATE INDEX ad_clicks_address ON catalog.ad_clicks (address, created_at DESC);
CREATE INDEX ad_clicks_user ON catalog.ad_clicks (user_id, restaurant_id, created_at DESC) WHERE user_id IS NOT NULL;
CREATE UNIQUE INDEX ad_clicks_order ON catalog.ad_clicks (order_id) WHERE order_id IS NOT NULL;
CREATE INDEX ad_clicks_created ON catalog.ad_clicks (created_at);

-- The ledger bills a day of clicks as one line. An 'ads' line keeps the price
-- in commission_paise and its GST in commission_gst_paise.
ALTER TABLE ledger.restaurant_lines DROP CONSTRAINT restaurant_lines_kind_check;
ALTER TABLE ledger.restaurant_lines ADD CONSTRAINT restaurant_lines_kind_check
    CHECK (kind IN ('sale', 'compensation', 'penalty', 'complaint', 'complaint_waived', 'ads'));
ALTER TABLE ledger.payouts
    ADD COLUMN ads_paise bigint NOT NULL DEFAULT 0,
    ADD COLUMN ads_gst_paise bigint NOT NULL DEFAULT 0;
