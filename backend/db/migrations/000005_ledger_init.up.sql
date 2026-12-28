-- Ledger service: double-entry bookkeeping in integer paise.
-- Every journal entry's postings sum to zero (checked at commit by a
-- deferred constraint trigger). Postings are never updated or deleted;
-- mistakes are fixed with a reversing entry.
CREATE SCHEMA IF NOT EXISTS ledger;

CREATE TABLE ledger.accounts (
    id          bigserial PRIMARY KEY,
    -- Stable name, e.g. platform:commission, restaurant:<uuid>:payable, rider:<uuid>:cash
    code        text NOT NULL UNIQUE,
    -- asset and expense balances grow with debits; liability, revenue and
    -- equity balances grow with credits.
    kind        text NOT NULL CHECK (kind IN ('asset', 'liability', 'revenue', 'expense', 'equity')),
    owner_type  text NOT NULL CHECK (owner_type IN ('platform', 'restaurant', 'rider', 'customer')),
    owner_id    uuid,
    name        text NOT NULL,
    created_at  timestamptz NOT NULL DEFAULT now(),
    CHECK ((owner_type = 'platform') = (owner_id IS NULL))
);

-- A restaurant's or rider's accounts, for their balance screen.
CREATE INDEX accounts_owner ON ledger.accounts (owner_type, owner_id);

CREATE TABLE ledger.entries (
    id          bigserial PRIMARY KEY,
    kind        text NOT NULL,              -- payment_captured, order_delivered, rider_payout, refund
    order_id    uuid,
    memo        text NOT NULL DEFAULT '',
    created_at  timestamptz NOT NULL DEFAULT now(),
    -- One entry of each kind per order: replayed events can't double-post.
    UNIQUE (kind, order_id)
);

CREATE INDEX entries_order ON ledger.entries (order_id);

CREATE TABLE ledger.postings (
    id            bigserial PRIMARY KEY,
    entry_id      bigint NOT NULL REFERENCES ledger.entries (id),
    account_id    bigint NOT NULL REFERENCES ledger.accounts (id),
    -- Positive is a debit, negative a credit.
    amount_paise  bigint NOT NULL CHECK (amount_paise <> 0),
    created_at    timestamptz NOT NULL DEFAULT now()
);

CREATE INDEX postings_entry ON ledger.postings (entry_id);
-- Balances and statements per account, newest first.
CREATE INDEX postings_account ON ledger.postings (account_id, id DESC);

CREATE FUNCTION ledger.check_entry_balanced() RETURNS trigger LANGUAGE plpgsql AS $$
DECLARE
    total bigint;
BEGIN
    SELECT coalesce(sum(amount_paise), 0) INTO total FROM ledger.postings WHERE entry_id = NEW.entry_id;
    IF total <> 0 THEN
        RAISE EXCEPTION 'ledger entry % does not balance (off by % paise)', NEW.entry_id, total
            USING ERRCODE = 'check_violation';
    END IF;
    RETURN NULL;
END;
$$;

CREATE CONSTRAINT TRIGGER postings_balanced
    AFTER INSERT ON ledger.postings
    DEFERRABLE INITIALLY DEFERRED
    FOR EACH ROW EXECUTE FUNCTION ledger.check_entry_balanced();

CREATE FUNCTION ledger.forbid_change() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    RAISE EXCEPTION 'ledger postings are append-only' USING ERRCODE = 'insufficient_privilege';
END;
$$;

CREATE TRIGGER postings_append_only
    BEFORE UPDATE OR DELETE ON ledger.postings
    FOR EACH ROW EXECUTE FUNCTION ledger.forbid_change();

-- Order events the ledger could not book (bad data, not outages). Kept for
-- an admin to look at instead of blocking every later event.
CREATE TABLE ledger.rejected_events (
    id          bigserial PRIMARY KEY,
    topic       text NOT NULL,
    order_id    uuid,
    reason      text NOT NULL,
    payload     jsonb NOT NULL,
    created_at  timestamptz NOT NULL DEFAULT now()
);

CREATE INDEX rejected_events_created ON ledger.rejected_events (created_at DESC);
