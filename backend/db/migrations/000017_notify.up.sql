-- Notification service (#26): push devices, preferences and consent, a log of
-- every message sent (or simulated), marketing campaigns, in-app chat and
-- masked calls.
CREATE SCHEMA IF NOT EXISTS notify;

-- Expo push tokens. One phone may move between accounts: the token is the key.
CREATE TABLE notify.devices (
    token        text PRIMARY KEY,
    user_id      uuid NOT NULL,
    app          text NOT NULL CHECK (app IN ('customer', 'rider')),
    platform     text NOT NULL DEFAULT '' CHECK (platform IN ('', 'android', 'ios', 'web')),
    locale       text NOT NULL DEFAULT 'en' CHECK (locale IN ('en', 'bn', 'hi')),
    created_at   timestamptz NOT NULL DEFAULT now(),
    last_seen_at timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX devices_user ON notify.devices (user_id, app);

-- What a person agreed to receive. Order updates are on unless muted;
-- marketing is off until they switch it on (consent, with when).
CREATE TABLE notify.preferences (
    user_id            uuid PRIMARY KEY,
    locale             text NOT NULL DEFAULT 'en' CHECK (locale IN ('en', 'bn', 'hi')),
    order_push         boolean NOT NULL DEFAULT true,
    order_sms          boolean NOT NULL DEFAULT true,
    marketing_push     boolean NOT NULL DEFAULT false,
    marketing_sms      boolean NOT NULL DEFAULT false,
    marketing_whatsapp boolean NOT NULL DEFAULT false,
    marketing_email    boolean NOT NULL DEFAULT false,
    consent_at         timestamptz,                 -- last time any marketing channel was switched on
    updated_at         timestamptz NOT NULL DEFAULT now()
);
-- Campaign audiences: everyone opted in to a channel.
CREATE INDEX preferences_marketing_push ON notify.preferences (user_id) WHERE marketing_push;
CREATE INDEX preferences_marketing_sms ON notify.preferences (user_id) WHERE marketing_sms;
CREATE INDEX preferences_marketing_whatsapp ON notify.preferences (user_id) WHERE marketing_whatsapp;
CREATE INDEX preferences_marketing_email ON notify.preferences (user_id) WHERE marketing_email;

-- Who is on each order, from order events: decides who may chat or call.
CREATE TABLE notify.orders (
    order_id      uuid PRIMARY KEY,
    code          text NOT NULL,
    customer_id   uuid NOT NULL,
    restaurant_id uuid NOT NULL,
    rider_id      uuid,
    status        text NOT NULL,
    updated_at    timestamptz NOT NULL
);

CREATE TABLE notify.campaigns (
    id          uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    name        text NOT NULL,
    channel     text NOT NULL CHECK (channel IN ('push', 'sms', 'whatsapp', 'email')),
    -- {"en": {"title": "...", "body": "..."}, "bn": {...}, "hi": {...}}
    content     jsonb NOT NULL,
    status      text NOT NULL DEFAULT 'sending' CHECK (status IN ('sending', 'sent')),
    recipients  integer NOT NULL DEFAULT 0,
    created_by  uuid NOT NULL,
    created_at  timestamptz NOT NULL DEFAULT now(),
    sent_at     timestamptz
);
CREATE INDEX campaigns_created ON notify.campaigns (created_at DESC);

-- Every message we sent or tried to send. Providers are simulated until
-- chosen, so this log is also how a tester sees what would have gone out.
CREATE TABLE notify.messages (
    id           bigserial PRIMARY KEY,
    user_id      uuid NOT NULL,
    channel      text NOT NULL CHECK (channel IN ('push', 'sms', 'whatsapp', 'email')),
    kind         text NOT NULL CHECK (kind IN ('order', 'chat', 'offer', 'marketing')),
    template     text NOT NULL,
    title        text NOT NULL DEFAULT '',
    body         text NOT NULL,
    status       text NOT NULL CHECK (status IN ('sent', 'simulated', 'failed', 'skipped')),
    error        text NOT NULL DEFAULT '',
    order_id     uuid,
    campaign_id  uuid,
    created_at   timestamptz NOT NULL DEFAULT now(),
    -- One message per order status per channel and user, so replayed events don't repeat.
    dedupe       text UNIQUE
);
CREATE INDEX messages_created ON notify.messages (created_at DESC);
CREATE INDEX messages_user ON notify.messages (user_id, created_at DESC);

-- Chat threads: "order:<id>" (customer and rider) and "support:<user id>" (a
-- customer or rider and our team).
CREATE TABLE notify.chat_threads (
    thread          text PRIMARY KEY,
    kind            text NOT NULL CHECK (kind IN ('order', 'support')),
    user_id         uuid NOT NULL,      -- the customer (order) or the person asking (support)
    user_role       text NOT NULL CHECK (user_role IN ('customer', 'rider')),
    order_id        uuid,
    status          text NOT NULL DEFAULT 'open' CHECK (status IN ('open', 'closed')),
    last_message_at timestamptz NOT NULL DEFAULT now(),
    last_sender     text NOT NULL DEFAULT '',  -- customer, rider or support
    last_preview    text NOT NULL DEFAULT ''
);
-- The support inbox: open threads, newest first.
CREATE INDEX chat_threads_inbox ON notify.chat_threads (kind, status, last_message_at DESC);

CREATE TABLE notify.chat_messages (
    id          bigserial PRIMARY KEY,
    thread      text NOT NULL REFERENCES notify.chat_threads (thread),
    sender_id   uuid NOT NULL,
    sender_role text NOT NULL CHECK (sender_role IN ('customer', 'rider', 'support')),
    body        text NOT NULL CHECK (length(body) BETWEEN 1 AND 1000),
    created_at  timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX chat_messages_thread ON notify.chat_messages (thread, id);
-- Rate limit per sender.
CREATE INDEX chat_messages_sender ON notify.chat_messages (sender_id, created_at DESC);

-- Masked calls placed through us (simulated bridge until a provider is chosen).
CREATE TABLE notify.calls (
    id          bigserial PRIMARY KEY,
    order_id    uuid NOT NULL,
    caller_id   uuid NOT NULL,
    caller_role text NOT NULL,
    callee_role text NOT NULL,
    created_at  timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX calls_order ON notify.calls (order_id, created_at DESC);
