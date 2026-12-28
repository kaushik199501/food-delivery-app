-- Devices ---------------------------------------------------------------------

-- name: UpsertDevice :exec
INSERT INTO notify.devices (token, user_id, app, platform, locale)
VALUES (@token, @user_id, @app, @platform, @locale)
ON CONFLICT (token) DO UPDATE SET user_id = EXCLUDED.user_id, app = EXCLUDED.app, platform = EXCLUDED.platform,
    locale = EXCLUDED.locale, last_seen_at = now();

-- name: DeleteDevice :exec
DELETE FROM notify.devices WHERE token = @token AND user_id = @user_id;

-- name: DeleteDeviceToken :exec
DELETE FROM notify.devices WHERE token = @token;

-- name: DevicesFor :many
SELECT * FROM notify.devices WHERE user_id = ANY(@user_ids::uuid[]) AND app = @app;

-- Preferences -----------------------------------------------------------------

-- name: GetPreferences :one
SELECT * FROM notify.preferences WHERE user_id = @user_id;

-- name: PreferencesFor :many
SELECT * FROM notify.preferences WHERE user_id = ANY(@user_ids::uuid[]);

-- name: SavePreferences :one
INSERT INTO notify.preferences (user_id, locale, order_push, order_sms, marketing_push, marketing_sms, marketing_whatsapp, marketing_email, consent_at)
VALUES (@user_id, @locale, @order_push, @order_sms, @marketing_push, @marketing_sms, @marketing_whatsapp, @marketing_email,
    CASE WHEN @marketing_push::boolean OR @marketing_sms::boolean OR @marketing_whatsapp::boolean OR @marketing_email::boolean THEN now() END)
ON CONFLICT (user_id) DO UPDATE SET locale = EXCLUDED.locale, order_push = EXCLUDED.order_push, order_sms = EXCLUDED.order_sms,
    marketing_push = EXCLUDED.marketing_push, marketing_sms = EXCLUDED.marketing_sms,
    marketing_whatsapp = EXCLUDED.marketing_whatsapp, marketing_email = EXCLUDED.marketing_email,
    consent_at = CASE
        WHEN (EXCLUDED.marketing_push AND NOT notify.preferences.marketing_push) OR (EXCLUDED.marketing_sms AND NOT notify.preferences.marketing_sms)
          OR (EXCLUDED.marketing_whatsapp AND NOT notify.preferences.marketing_whatsapp) OR (EXCLUDED.marketing_email AND NOT notify.preferences.marketing_email)
        THEN now() ELSE notify.preferences.consent_at END,
    updated_at = now()
RETURNING *;

-- name: Unsubscribe :exec
UPDATE notify.preferences SET
    marketing_push = CASE WHEN @channel::text IN ('push', 'all') THEN false ELSE marketing_push END,
    marketing_sms = CASE WHEN @channel::text IN ('sms', 'all') THEN false ELSE marketing_sms END,
    marketing_whatsapp = CASE WHEN @channel::text IN ('whatsapp', 'all') THEN false ELSE marketing_whatsapp END,
    marketing_email = CASE WHEN @channel::text IN ('email', 'all') THEN false ELSE marketing_email END,
    updated_at = now()
WHERE user_id = @user_id;

-- name: MarketingAudience :many
-- Everyone opted in to a channel, in pages by user id.
SELECT user_id, locale FROM notify.preferences
WHERE CASE @channel::text WHEN 'push' THEN marketing_push WHEN 'sms' THEN marketing_sms WHEN 'whatsapp' THEN marketing_whatsapp ELSE marketing_email END
  AND user_id > @after
ORDER BY user_id
LIMIT 500;

-- name: CountAudience :one
SELECT count(*) FROM notify.preferences
WHERE CASE @channel::text WHEN 'push' THEN marketing_push WHEN 'sms' THEN marketing_sms WHEN 'whatsapp' THEN marketing_whatsapp ELSE marketing_email END;

-- Orders ----------------------------------------------------------------------

-- name: UpsertOrder :exec
INSERT INTO notify.orders (order_id, code, customer_id, restaurant_id, rider_id, status, updated_at)
VALUES (@order_id, @code, @customer_id, @restaurant_id, @rider_id, @status, @updated_at)
ON CONFLICT (order_id) DO UPDATE SET rider_id = coalesce(EXCLUDED.rider_id, notify.orders.rider_id), status = EXCLUDED.status, updated_at = EXCLUDED.updated_at
WHERE notify.orders.updated_at <= EXCLUDED.updated_at;

-- name: GetOrder :one
SELECT * FROM notify.orders WHERE order_id = @order_id;

-- Messages --------------------------------------------------------------------

-- name: InsertMessage :one
INSERT INTO notify.messages (user_id, channel, kind, template, title, body, status, error, order_id, campaign_id, dedupe)
VALUES (@user_id, @channel, @kind, @template, @title, @body, @status, @error, @order_id, @campaign_id, @dedupe)
ON CONFLICT (dedupe) DO NOTHING
RETURNING id;

-- name: SetMessageStatus :exec
UPDATE notify.messages SET status = @status, error = @error WHERE id = @id;

-- name: ListMessages :many
SELECT * FROM notify.messages
WHERE (sqlc.narg(user_id)::uuid IS NULL OR user_id = sqlc.narg(user_id)::uuid)
  AND (sqlc.narg(before_id)::bigint IS NULL OR id < sqlc.narg(before_id)::bigint)
ORDER BY id DESC
LIMIT 100;

-- Campaigns -------------------------------------------------------------------

-- name: CreateCampaign :one
INSERT INTO notify.campaigns (name, channel, content, created_by) VALUES (@name, @channel, @content, @created_by) RETURNING *;

-- name: FinishCampaign :exec
UPDATE notify.campaigns SET status = 'sent', recipients = @recipients, sent_at = now() WHERE id = @id;

-- name: ListCampaigns :many
SELECT * FROM notify.campaigns ORDER BY created_at DESC LIMIT 50;

-- Chat ------------------------------------------------------------------------

-- name: UpsertThread :exec
INSERT INTO notify.chat_threads (thread, kind, user_id, user_role, order_id, status, last_message_at, last_sender, last_preview)
VALUES (@thread, @kind, @user_id, @user_role, @order_id, 'open', now(), @last_sender, @last_preview)
ON CONFLICT (thread) DO UPDATE SET status = 'open', last_message_at = now(), last_sender = EXCLUDED.last_sender, last_preview = EXCLUDED.last_preview;

-- name: GetThread :one
SELECT * FROM notify.chat_threads WHERE thread = @thread;

-- name: InsertChatMessage :one
INSERT INTO notify.chat_messages (thread, sender_id, sender_role, body) VALUES (@thread, @sender_id, @sender_role, @body) RETURNING *;

-- name: ListChatMessages :many
SELECT * FROM notify.chat_messages WHERE thread = @thread AND id > @after ORDER BY id LIMIT 200;

-- name: SupportInbox :many
SELECT * FROM notify.chat_threads
WHERE kind = 'support' AND status = @status
ORDER BY last_message_at DESC
LIMIT 100;

-- name: CloseThread :execrows
UPDATE notify.chat_threads SET status = 'closed' WHERE thread = @thread AND kind = 'support';

-- name: CountRecentChat :one
-- Rate limit: messages one person sent in the last minute.
SELECT count(*) FROM notify.chat_messages WHERE sender_id = @sender_id AND created_at > now() - interval '1 minute';

-- Calls -----------------------------------------------------------------------

-- name: InsertCall :exec
INSERT INTO notify.calls (order_id, caller_id, caller_role, callee_role) VALUES (@order_id, @caller_id, @caller_role, @callee_role);
