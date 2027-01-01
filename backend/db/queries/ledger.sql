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

-- Settlements (#25) ---------------------------------------------------------

-- name: GetSetting :one
SELECT value FROM ledger.settings WHERE key = @key;

-- name: PutSetting :exec
INSERT INTO ledger.settings (key, value, updated_by, updated_at)
VALUES (@key, @value, @updated_by, now())
ON CONFLICT (key) DO UPDATE SET value = EXCLUDED.value, updated_by = EXCLUDED.updated_by, updated_at = now();

-- name: InsertRestaurantLine :exec
INSERT INTO ledger.restaurant_lines (restaurant_id, order_id, order_code, kind, at, food_paise, food_gst_paise, fees_gst_paise, commission_paise, commission_gst_paise, net_paise)
VALUES (@restaurant_id, @order_id, @order_code, @kind, @at, @food_paise, @food_gst_paise, @fees_gst_paise, @commission_paise, @commission_gst_paise, @net_paise)
ON CONFLICT (kind, order_id) DO NOTHING;

-- name: OpenTotals :many
-- Unsettled lines up to a moment, per restaurant: what a payout run pays.
SELECT restaurant_id,
       count(*) FILTER (WHERE kind = 'sale')::int AS orders,
       coalesce(sum(food_paise), 0)::bigint AS food_paise,
       coalesce(sum(food_gst_paise), 0)::bigint AS food_gst_paise,
       coalesce(sum(commission_paise) FILTER (WHERE kind <> 'ads'), 0)::bigint AS commission_paise,
       coalesce(sum(commission_gst_paise) FILTER (WHERE kind <> 'ads'), 0)::bigint AS commission_gst_paise,
       coalesce(sum(commission_paise) FILTER (WHERE kind = 'ads'), 0)::bigint AS ads_paise,
       coalesce(sum(commission_gst_paise) FILTER (WHERE kind = 'ads'), 0)::bigint AS ads_gst_paise,
       coalesce(sum(net_paise) FILTER (WHERE kind NOT IN ('sale', 'ads')), 0)::bigint AS adjustments_paise,
       coalesce(sum(net_paise), 0)::bigint AS net_paise,
       min(at)::timestamptz AS first_at
FROM ledger.restaurant_lines
WHERE payout_id IS NULL AND at < @before
  AND (sqlc.narg(restaurant_id)::uuid IS NULL OR restaurant_id = sqlc.narg(restaurant_id)::uuid)
GROUP BY restaurant_id
ORDER BY restaurant_id;

-- name: NextInvoiceNumber :one
INSERT INTO ledger.invoice_counters (fy, last) VALUES (@fy, 1)
ON CONFLICT (fy) DO UPDATE SET last = ledger.invoice_counters.last + 1
RETURNING last;

-- name: InsertPayout :one
INSERT INTO ledger.payouts (id, restaurant_id, period_start, period_end, orders, food_paise, food_gst_paise, commission_paise, commission_gst_paise,
    ads_paise, ads_gst_paise, adjustments_paise, net_paise, tds_paise, tcs_paise, pay_paise, invoice_no, invoice_date, billing)
VALUES (@id, @restaurant_id, @period_start, @period_end, @orders, @food_paise, @food_gst_paise, @commission_paise, @commission_gst_paise,
    @ads_paise, @ads_gst_paise, @adjustments_paise, @net_paise, @tds_paise, @tcs_paise, @pay_paise, @invoice_no, @invoice_date, @billing)
ON CONFLICT (restaurant_id, period_start) DO NOTHING
RETURNING id;

-- name: SettleLines :one
-- Ties a restaurant's open lines to a payout and returns their totals in one
-- step, so a line booked meanwhile is either in both or in neither.
WITH s AS (
    UPDATE ledger.restaurant_lines SET payout_id = @payout_id
    WHERE restaurant_id = @restaurant_id AND payout_id IS NULL AND at < @before
    RETURNING kind, food_paise, food_gst_paise, commission_paise, commission_gst_paise, net_paise
)
SELECT count(*) FILTER (WHERE kind = 'sale')::int AS orders,
       coalesce(sum(food_paise), 0)::bigint AS food_paise,
       coalesce(sum(food_gst_paise), 0)::bigint AS food_gst_paise,
       coalesce(sum(commission_paise) FILTER (WHERE kind <> 'ads'), 0)::bigint AS commission_paise,
       coalesce(sum(commission_gst_paise) FILTER (WHERE kind <> 'ads'), 0)::bigint AS commission_gst_paise,
       coalesce(sum(commission_paise) FILTER (WHERE kind = 'ads'), 0)::bigint AS ads_paise,
       coalesce(sum(commission_gst_paise) FILTER (WHERE kind = 'ads'), 0)::bigint AS ads_gst_paise,
       coalesce(sum(net_paise) FILTER (WHERE kind NOT IN ('sale', 'ads')), 0)::bigint AS adjustments_paise,
       coalesce(sum(net_paise), 0)::bigint AS net_paise,
       count(*)::int AS lines
FROM s;

-- name: UnsettleLines :exec
UPDATE ledger.restaurant_lines SET payout_id = NULL WHERE payout_id = @payout_id;

-- name: InsertPayoutRun :one
INSERT INTO ledger.payout_runs (period_start, payouts, run_by) VALUES (@period_start, 0, @run_by)
ON CONFLICT (period_start) DO NOTHING
RETURNING period_start;

-- name: SetPayoutRunCount :exec
UPDATE ledger.payout_runs SET payouts = @payouts WHERE period_start = @period_start;

-- name: GetPayoutRun :one
SELECT * FROM ledger.payout_runs WHERE period_start = @period_start;

-- name: GetPayout :one
SELECT * FROM ledger.payouts WHERE id = @id;

-- name: ListPayouts :many
SELECT * FROM ledger.payouts
WHERE (sqlc.narg(period_start)::date IS NULL OR period_start = sqlc.narg(period_start)::date)
  AND (sqlc.narg(status)::text IS NULL OR status = sqlc.narg(status)::text)
  AND (sqlc.narg(restaurant_id)::uuid IS NULL OR restaurant_id = sqlc.narg(restaurant_id)::uuid)
ORDER BY period_start DESC, created_at DESC
LIMIT @max_rows;

-- name: ClaimPayouts :many
-- Ready (or failed, on retry) payouts to send; sending stops a second click.
UPDATE ledger.payouts SET status = 'sending', attempts = attempts + 1
WHERE id IN (
    SELECT id FROM ledger.payouts
    WHERE status = ANY(@statuses::text[]) AND (sqlc.narg(id)::uuid IS NULL OR id = sqlc.narg(id)::uuid)
    ORDER BY created_at LIMIT 200 FOR UPDATE SKIP LOCKED
)
RETURNING *;

-- name: MarkPayoutPaid :one
UPDATE ledger.payouts SET status = 'paid', reference = @reference, failure = '', paid_at = now()
WHERE id = @id AND status IN ('sending', 'ready', 'failed')
RETURNING *;

-- name: MarkPayoutFailed :exec
UPDATE ledger.payouts SET status = 'failed', failure = @failure WHERE id = @id AND status = 'sending';

-- name: PayoutLines :many
SELECT * FROM ledger.restaurant_lines WHERE payout_id = @payout_id ORDER BY at, id;

-- name: OpenLines :many
SELECT * FROM ledger.restaurant_lines WHERE restaurant_id = @restaurant_id AND payout_id IS NULL ORDER BY at DESC, id DESC LIMIT 200;

-- name: LinesBetween :many
-- Finance export: every line in a date range (India time).
SELECT * FROM ledger.restaurant_lines WHERE at >= @from_at AND at < @to_at ORDER BY at, id LIMIT 100000;

-- name: PayoutsBetween :many
SELECT * FROM ledger.payouts WHERE invoice_date >= @from_date AND invoice_date <= @to_date ORDER BY invoice_no;

-- name: GSTSummary :one
SELECT coalesce(sum(food_paise) FILTER (WHERE kind = 'sale'), 0)::bigint AS food_paise,
       coalesce(sum(food_gst_paise), 0)::bigint AS food_gst_paise,
       coalesce(sum(fees_gst_paise), 0)::bigint AS fees_gst_paise,
       coalesce(sum(commission_paise) FILTER (WHERE kind <> 'ads'), 0)::bigint AS commission_paise,
       coalesce(sum(commission_gst_paise) FILTER (WHERE kind <> 'ads'), 0)::bigint AS commission_gst_paise,
       coalesce(sum(commission_paise) FILTER (WHERE kind = 'ads'), 0)::bigint AS ads_paise,
       coalesce(sum(commission_gst_paise) FILTER (WHERE kind = 'ads'), 0)::bigint AS ads_gst_paise,
       count(*) FILTER (WHERE kind = 'sale')::int AS orders
FROM ledger.restaurant_lines WHERE at >= @from_at AND at < @to_at;

-- name: TDSSummary :one
SELECT coalesce(sum(tds_paise), 0)::bigint AS tds_paise, coalesce(sum(tcs_paise), 0)::bigint AS tcs_paise,
       coalesce(sum(pay_paise) FILTER (WHERE status = 'paid'), 0)::bigint AS paid_paise, count(*)::int AS payouts
FROM ledger.payouts WHERE invoice_date >= @from_date AND invoice_date <= @to_date;

-- ---------- Rider pay (#52) ----------

-- name: LockRiderPay :exec
-- One payout at a time per rider, until the transaction ends.
SELECT pg_advisory_xact_lock(hashtextextended(CAST(@rider_id::uuid AS text), 52));

-- name: GetRiderPayout :one
SELECT * FROM ledger.rider_payouts WHERE id = @id;

-- name: InsertRiderPayout :one
INSERT INTO ledger.rider_payouts (id, rider_id, kind, amount_paise, fee_paise, pay_paise, bank_last4, period_start, created_at, tried_at)
VALUES (@id, @rider_id, @kind, @amount_paise, @fee_paise, @pay_paise, @bank_last4, @period_start, @created_at, @created_at)
RETURNING *;

-- name: ListRiderPayouts :many
SELECT * FROM ledger.rider_payouts WHERE rider_id = @rider_id ORDER BY created_at DESC LIMIT 30;

-- name: AdminRiderPayouts :many
SELECT * FROM ledger.rider_payouts
WHERE created_at >= @since AND created_at < @until AND (sqlc.narg(status)::text IS NULL OR status = sqlc.narg(status))
  AND (sqlc.narg(kind)::text IS NULL OR kind = sqlc.narg(kind))
ORDER BY created_at DESC LIMIT 500;

-- name: InstantToday :one
SELECT count(*)::int AS times, coalesce(sum(amount_paise), 0)::bigint AS amount_paise
FROM ledger.rider_payouts WHERE rider_id = @rider_id AND kind = 'instant' AND status <> 'failed' AND created_at >= @since;

-- name: RiderEarned :one
-- Pay, tips and bonuses since a time, and when the first ever came in.
SELECT coalesce(-sum(p.amount_paise) FILTER (WHERE p.created_at >= @since), 0)::bigint AS earned_paise,
       coalesce(min(p.created_at), now())::timestamptz AS first_at
FROM ledger.postings p
JOIN ledger.accounts a ON a.id = p.account_id
JOIN ledger.entries e ON e.id = p.entry_id
WHERE a.code = @payable_code AND p.amount_paise < 0 AND e.kind <> 'rider_payout_returned';

-- name: RidersToPay :many
-- Riders we owe at least this much, after the cash they hold and any advance,
-- who have not had this week's payout. Every rider account counts: what we owe
-- is negative (credit), cash and advances are positive.
SELECT a.owner_id, (-sum(p.amount_paise))::bigint AS net_paise
FROM ledger.accounts a JOIN ledger.postings p ON p.account_id = a.id
WHERE a.owner_type = 'rider'
  AND NOT EXISTS (SELECT 1 FROM ledger.rider_payouts x WHERE x.rider_id = a.owner_id AND x.kind = 'weekly' AND x.period_start = @period_start)
GROUP BY a.owner_id
HAVING -sum(p.amount_paise) >= @min_paise::bigint;

-- name: RidersWithAdvance :many
SELECT a.owner_id FROM ledger.accounts a JOIN ledger.postings p ON p.account_id = a.id
WHERE a.owner_type = 'rider' AND a.name = 'Advance to rider'
GROUP BY a.owner_id HAVING sum(p.amount_paise) > 0;

-- name: ClaimSendingRiderPayouts :many
-- Payouts whose bank call never answered: try again. The bank knows them by id.
UPDATE ledger.rider_payouts SET tried_at = @now
WHERE id IN (
    SELECT x.id FROM ledger.rider_payouts x WHERE x.status = 'sending' AND x.tried_at < @before
    ORDER BY x.created_at LIMIT 50 FOR UPDATE SKIP LOCKED
)
RETURNING *;

-- name: MarkRiderPayoutPaid :execrows
UPDATE ledger.rider_payouts SET status = 'paid', reference = @reference, paid_at = @paid_at WHERE id = @id AND status = 'sending';

-- name: MarkRiderPayoutFailed :execrows
UPDATE ledger.rider_payouts SET status = 'failed', failure = @failure WHERE id = @id AND status = 'sending';

-- name: GetRiderRun :one
SELECT * FROM ledger.rider_runs WHERE period_start = @period_start;

-- name: InsertRiderRun :exec
INSERT INTO ledger.rider_runs (period_start, payouts) VALUES (@period_start, @payouts) ON CONFLICT DO NOTHING;

-- name: RiderPaySummary :one
SELECT coalesce(sum(pay_paise) FILTER (WHERE status = 'paid'), 0)::bigint AS paid_paise,
       coalesce(sum(fee_paise) FILTER (WHERE status = 'paid'), 0)::bigint AS fee_paise,
       count(*) FILTER (WHERE status = 'sending')::int AS sending
FROM ledger.rider_payouts WHERE created_at >= @since AND created_at < @until;

-- name: AdvancesOut :one
SELECT coalesce(sum(p.amount_paise), 0)::bigint FROM ledger.postings p JOIN ledger.accounts a ON a.id = p.account_id
WHERE a.owner_type = 'rider' AND a.name = 'Advance to rider';
