-- ---------- attempts ----------

-- name: CreatePayment :one
INSERT INTO payments.payments (order_id, customer_id, amount_paise, provider, provider_order_id, purpose)
VALUES (@order_id, @customer_id, @amount_paise, @provider, @provider_order_id, @purpose)
RETURNING *;

-- name: GetPaymentByProviderOrder :one
SELECT * FROM payments.payments WHERE provider_order_id = @provider_order_id FOR UPDATE;

-- name: CapturePayment :exec
UPDATE payments.payments
SET status = 'captured', provider_payment_id = @provider_payment_id, method = @method,
    captured_at = @captured_at, updated_at = now()
WHERE id = @id;

-- name: FailPayment :exec
UPDATE payments.payments SET status = 'failed', failure_reason = @failure_reason, updated_at = now()
WHERE id = @id AND status = 'created';

-- name: CapturedPaymentForOrder :one
SELECT * FROM payments.payments WHERE order_id = @order_id AND status = 'captured' AND purpose = 'order'
ORDER BY captured_at LIMIT 1;

-- name: OpenAttemptsForOrders :many
-- Attempts not yet settled, for orders about to expire (asked of the gateway first).
SELECT * FROM payments.payments WHERE order_id = ANY(@order_ids::uuid[]) AND status = 'created';

-- name: LatestPaymentsForOrders :many
-- The newest attempt per order, for the admin order screens (one query).
SELECT DISTINCT ON (order_id) * FROM payments.payments
WHERE order_id = ANY(@order_ids::uuid[]) AND purpose = 'order'
ORDER BY order_id, created_at DESC;

-- name: ListPayments :many
SELECT * FROM payments.payments
WHERE (sqlc.narg(status)::text IS NULL OR status = sqlc.narg(status))
ORDER BY created_at DESC
LIMIT @max_rows OFFSET @skip;

-- name: CapturedBetween :many
SELECT * FROM payments.payments
WHERE status = 'captured' AND captured_at >= @from_time AND captured_at < @to_time
ORDER BY captured_at;

-- ---------- refunds ----------

-- name: CreateRefund :one
-- At most one refund of each kind per order: the order's own (cancel) and one from support.
INSERT INTO payments.refunds (order_id, kind, payment_id, customer_id, amount_paise, destination, status, reason, processed_at)
VALUES (@order_id, @kind, @payment_id, @customer_id, @amount_paise, @destination, @status, @reason, @processed_at)
ON CONFLICT (order_id, kind) DO NOTHING
RETURNING *;

-- name: ClaimPendingRefunds :many
-- Refunds still to send to the gateway; SKIP LOCKED lets several servers share the work.
SELECT * FROM payments.refunds
WHERE status = 'pending' AND (attempts = 0 OR created_at < now() - make_interval(secs => 30 * attempts))
ORDER BY created_at
LIMIT 20
FOR UPDATE SKIP LOCKED;

-- name: GetRefundForUpdate :one
SELECT * FROM payments.refunds WHERE id = @id FOR UPDATE SKIP LOCKED;

-- name: RefundProcessed :exec
UPDATE payments.refunds SET status = 'processed', provider_refund_id = @provider_refund_id, processed_at = now(),
    attempts = attempts + 1, last_error = ''
WHERE id = @id;

-- name: RefundAttemptFailed :exec
-- After 10 tries it is marked failed for a person to look at.
UPDATE payments.refunds SET attempts = attempts + 1, last_error = @last_error,
    status = CASE WHEN attempts + 1 >= 10 THEN 'failed' ELSE 'pending' END
WHERE id = @id;

-- name: ListRefunds :many
SELECT * FROM payments.refunds
WHERE (sqlc.narg(status)::text IS NULL OR status = sqlc.narg(status))
ORDER BY created_at DESC
LIMIT @max_rows OFFSET @skip;

-- name: RefundsForOrders :many
SELECT * FROM payments.refunds WHERE order_id = ANY(@order_ids::uuid[]);

-- ---------- wallet ----------

-- name: LockWallet :one
-- Creates the wallet on first use, then locks it for this transaction.
INSERT INTO payments.wallets (customer_id) VALUES (@customer_id)
ON CONFLICT (customer_id) DO UPDATE SET customer_id = EXCLUDED.customer_id
RETURNING *;

-- name: SetWalletBalance :exec
UPDATE payments.wallets SET balance_paise = @balance_paise, updated_at = now() WHERE customer_id = @customer_id;

-- name: InsertWalletTxn :one
INSERT INTO payments.wallet_txns (customer_id, amount_paise, kind, order_id, note, balance_after_paise)
VALUES (@customer_id, @amount_paise, @kind, @order_id, @note, @balance_after_paise)
ON CONFLICT DO NOTHING
RETURNING id;

-- name: GetWallet :one
SELECT * FROM payments.wallets WHERE customer_id = @customer_id;

-- name: ListWalletTxns :many
SELECT * FROM payments.wallet_txns
WHERE customer_id = @customer_id AND (sqlc.narg(before_id)::bigint IS NULL OR id < sqlc.narg(before_id))
ORDER BY id DESC
LIMIT 30;

-- ---------- simulated gateway ----------

-- name: SimCreate :exec
INSERT INTO payments.sim_gateway (provider_order_id, amount_paise, return_url) VALUES (@provider_order_id, @amount_paise, @return_url);

-- name: SimGet :one
SELECT * FROM payments.sim_gateway WHERE provider_order_id = @provider_order_id;

-- name: SimSettle :one
UPDATE payments.sim_gateway
SET status = @status, provider_payment_id = @provider_payment_id, method = @method,
    captured_at = CASE WHEN @status = 'captured' THEN now() END
WHERE provider_order_id = @provider_order_id AND status = 'created'
RETURNING *;

-- name: SimRefund :one
UPDATE payments.sim_gateway SET refunded_paise = refunded_paise + @amount_paise
WHERE provider_payment_id = @provider_payment_id AND refunded_paise + @amount_paise <= amount_paise
RETURNING *;

-- name: SimCapturedBetween :many
SELECT * FROM payments.sim_gateway
WHERE status = 'captured' AND captured_at >= @from_time AND captured_at < @to_time;

-- ---------- reconciliation ----------

-- name: SaveReconRun :exec
INSERT INTO payments.recon_runs (day, ours_count, ours_paise, theirs_count, theirs_paise, matched, mismatches)
VALUES (@day, @ours_count, @ours_paise, @theirs_count, @theirs_paise, @matched, @mismatches)
ON CONFLICT (day) DO UPDATE SET ran_at = now(), ours_count = EXCLUDED.ours_count, ours_paise = EXCLUDED.ours_paise,
    theirs_count = EXCLUDED.theirs_count, theirs_paise = EXCLUDED.theirs_paise,
    matched = EXCLUDED.matched, mismatches = EXCLUDED.mismatches;

-- name: ClearReconItems :exec
DELETE FROM payments.recon_items WHERE day = @day;

-- name: InsertReconItems :copyfrom
INSERT INTO payments.recon_items (day, kind, provider_payment_id, order_id, ours_paise, theirs_paise)
VALUES (@day, @kind, @provider_payment_id, @order_id, @ours_paise, @theirs_paise);

-- name: ListReconRuns :many
SELECT * FROM payments.recon_runs ORDER BY day DESC LIMIT 60;

-- name: ListReconItems :many
SELECT * FROM payments.recon_items WHERE day = @day ORDER BY kind, provider_payment_id;

-- name: GetPayment :one
SELECT * FROM payments.payments WHERE id = @id;

-- name: GetReconRun :one
SELECT * FROM payments.recon_runs WHERE day = @day;

-- name: CapturedPaymentFor :one
-- The payment behind something other than an order (a membership, #40).
SELECT * FROM payments.payments WHERE order_id = @order_id AND status = 'captured' AND purpose = @purpose
ORDER BY captured_at LIMIT 1;
