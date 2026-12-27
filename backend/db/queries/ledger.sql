-- name: UpsertAccount :one
INSERT INTO ledger.accounts (code, kind, owner_type, owner_id, name)
VALUES (@code, @kind, @owner_type, @owner_id, @name)
ON CONFLICT (code) DO UPDATE SET code = EXCLUDED.code
RETURNING id;

-- name: CreateEntry :one
-- Returns no row when this kind of entry already exists for the order.
INSERT INTO ledger.entries (kind, order_id, memo)
VALUES (@kind, @order_id, @memo)
ON CONFLICT (kind, order_id) DO NOTHING
RETURNING id;

-- name: InsertPostings :copyfrom
INSERT INTO ledger.postings (entry_id, account_id, amount_paise) VALUES (@entry_id, @account_id, @amount_paise);

-- name: ListOwnerBalances :many
SELECT a.id, a.code, a.kind, a.name, coalesce(sum(p.amount_paise), 0)::bigint AS debit_minus_credit_paise
FROM ledger.accounts a
LEFT JOIN ledger.postings p ON p.account_id = a.id
WHERE a.owner_type = @owner_type AND a.owner_id IS NOT DISTINCT FROM sqlc.narg(owner_id)::uuid
GROUP BY a.id
ORDER BY a.code;

-- name: ListAllBalances :many
SELECT a.id, a.code, a.kind, a.owner_type, a.owner_id, a.name, coalesce(sum(p.amount_paise), 0)::bigint AS debit_minus_credit_paise
FROM ledger.accounts a
LEFT JOIN ledger.postings p ON p.account_id = a.id
GROUP BY a.id
ORDER BY a.owner_type, a.code
LIMIT @max_rows;

-- name: ListOrderPostings :many
SELECT e.id AS entry_id, e.kind AS entry_kind, e.memo, e.created_at, a.code, a.name, p.amount_paise
FROM ledger.entries e
JOIN ledger.postings p ON p.entry_id = e.id
JOIN ledger.accounts a ON a.id = p.account_id
WHERE e.order_id = @order_id
ORDER BY e.id, p.id;

-- name: ListAccountPostings :many
SELECT p.id, p.amount_paise, p.created_at, e.kind AS entry_kind, e.order_id, e.memo
FROM ledger.postings p
JOIN ledger.entries e ON e.id = p.entry_id
WHERE p.account_id = @account_id AND (sqlc.narg(before_id)::bigint IS NULL OR p.id < sqlc.narg(before_id)::bigint)
ORDER BY p.id DESC
LIMIT 50;

-- name: GetAccountByID :one
SELECT * FROM ledger.accounts WHERE id = @id;

-- name: TrialBalance :one
-- Sum of every posting ever: always zero in a healthy ledger.
SELECT coalesce(sum(amount_paise), 0)::bigint FROM ledger.postings;

-- name: InsertRejectedEvent :exec
INSERT INTO ledger.rejected_events (topic, order_id, reason, payload) VALUES (@topic, @order_id, @reason, @payload);

-- name: ListRejectedEvents :many
SELECT id, topic, order_id, reason, payload, created_at FROM ledger.rejected_events ORDER BY created_at DESC LIMIT 100;
