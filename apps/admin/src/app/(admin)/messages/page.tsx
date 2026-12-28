"use client";

import type { Campaign, InboxThread, MessageChannel } from "@fd/api-client";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { useEffect, useRef, useState, type FormEvent } from "react";

import { Empty, ErrorNote, Pill, when } from "@/components/ui";
import { campaignContent, campaignProblem, emptyDraft, LIMITS, threadUser, type Draft, type Lang } from "@/lib/messages";
import { useSession } from "@/lib/session";

type Tab = "support" | "offers" | "log";

const CHANNELS: [MessageChannel, string][] = [
  ["push", "App notification"],
  ["sms", "SMS"],
  ["whatsapp", "WhatsApp"],
  ["email", "Email"],
];
const LANGS: [Lang, string][] = [
  ["en", "English"],
  ["bn", "Bengali"],
  ["hi", "Hindi"],
];

function apiError(error: unknown, fallback: string): Error {
  return new Error((error as { error?: { message?: string } } | undefined)?.error?.message ?? fallback);
}

/** Customer and rider support chats, offers to people who opted in, and every message we sent (#26). */
export default function MessagesPage() {
  const [tab, setTab] = useState<Tab>("support");
  return (
    <main>
      <h1>Messages</h1>
      <div className="filters" role="tablist">
        {(
          [
            ["support", "Support chats"],
            ["offers", "Send an offer"],
            ["log", "Message log"],
          ] as const
        ).map(([k, label]) => (
          <button key={k} role="tab" aria-selected={tab === k} aria-pressed={tab === k} className="btn btn-small btn-chip" onClick={() => setTab(k)}>
            {label}
          </button>
        ))}
      </div>
      {tab === "support" ? <SupportTab /> : tab === "offers" ? <OffersTab /> : <LogTab />}
    </main>
  );
}

function SupportTab() {
  const { api } = useSession();
  const [status, setStatus] = useState<"open" | "closed">("open");
  const [open, setOpen] = useState<InboxThread | null>(null);
  const inbox = useQuery({
    queryKey: ["support", status],
    queryFn: async () => {
      const { data, error } = await api.notify.GET("/v1/notify/admin/support", { params: { query: { status } }, cache: "no-store" });
      if (!data) throw apiError(error, "Could not load support chats");
      return data.threads;
    },
    refetchInterval: 10_000,
  });
  const waiting = inbox.data?.filter((t) => t.waiting).length ?? 0;

  return (
    <div className="split">
      <section aria-label="Conversations">
        <div className="filters">
          <select aria-label="Show" value={status} onChange={(e) => setStatus(e.target.value as "open" | "closed")}>
            <option value="open">Open</option>
            <option value="closed">Closed</option>
          </select>
          {status === "open" && waiting > 0 ? <span className="bad-text">{waiting} waiting for a reply</span> : null}
        </div>
        <ErrorNote error={inbox.error} />
        {inbox.data?.length === 0 ? <Empty>{status === "open" ? "No open chats. Nice." : "No closed chats yet."}</Empty> : null}
        <ul className="inbox">
          {inbox.data?.map((t) => (
            <li key={t.thread}>
              <button className={`inbox-row${open?.thread === t.thread ? " on" : ""}`} onClick={() => setOpen(t)}>
                <span className="inbox-head">
                  <strong>{t.user_role === "rider" ? "Rider" : "Customer"}</strong>
                  {t.waiting ? <Pill value="pending" label="waiting" /> : null}
                  <span className="muted">{when(t.last_message_at)}</span>
                </span>
                <span className="muted">{t.last_preview}</span>
              </button>
            </li>
          ))}
        </ul>
      </section>
      <section aria-label="Chat">{open ? <SupportChat key={open.thread} t={open} onClosed={() => setOpen(null)} /> : <Empty>Pick a conversation.</Empty>}</section>
    </div>
  );
}

function SupportChat({ t, onClosed }: { t: InboxThread; onClosed: () => void }) {
  const { api } = useSession();
  const qc = useQueryClient();
  const [text, setText] = useState("");
  const end = useRef<HTMLDivElement>(null);
  const key = ["chat", t.thread];
  const chat = useQuery({
    queryKey: key,
    queryFn: async () => {
      const { data, error } = await api.notify.GET("/v1/notify/chat/{thread}", { params: { path: { thread: t.thread } }, cache: "no-store" });
      if (!data) throw apiError(error, "Could not load the chat");
      return data;
    },
    refetchInterval: 5000,
  });
  useEffect(() => {
    end.current?.scrollIntoView({ block: "end" });
  }, [chat.data?.messages.length]);

  const send = useMutation({
    mutationFn: async (body: string) => {
      const { data, error } = await api.notify.POST("/v1/notify/chat/{thread}", { params: { path: { thread: t.thread } }, body: { body } });
      if (!data) throw apiError(error, "Not sent");
      return data;
    },
    onSuccess: () => {
      setText("");
      void qc.invalidateQueries({ queryKey: key });
      void qc.invalidateQueries({ queryKey: ["support"] });
    },
  });
  const close = useMutation({
    mutationFn: async () => {
      const { error } = await api.notify.POST("/v1/notify/admin/support/{thread}/close", { params: { path: { thread: t.thread } } });
      if (error) throw apiError(error, "Could not close");
    },
    onSuccess: () => {
      void qc.invalidateQueries({ queryKey: ["support"] });
      onClosed();
    },
  });
  const submit = (e: FormEvent) => {
    e.preventDefault();
    if (text.trim()) send.mutate(text.trim());
  };

  return (
    <div className="card">
      <div className="card-head">
        <h2>
          {t.user_role === "rider" ? "Rider" : "Customer"} <span className="muted">{threadUser(t.thread).slice(0, 8)}</span>
        </h2>
        {t.status === "open" ? (
          <button className="btn btn-small" disabled={close.isPending} onClick={() => close.mutate()}>
            Mark done
          </button>
        ) : (
          <Pill value="ok" label="closed" />
        )}
      </div>
      <ErrorNote error={chat.error ?? send.error ?? close.error} />
      <div className="chat" aria-live="polite">
        {chat.data?.messages.map((m) => (
          <div key={m.id} className={`bubble ${m.sender_role === "support" ? "mine" : ""}`}>
            <div>{m.body}</div>
            <div className="muted small">
              {m.sender_role === "support" ? "Support" : t.user_role === "rider" ? "Rider" : "Customer"} · {when(m.at)}
            </div>
          </div>
        ))}
        <div ref={end} />
      </div>
      <form onSubmit={submit} className="field">
        <label htmlFor="reply">Reply</label>
        <textarea id="reply" rows={3} maxLength={1000} value={text} onChange={(e) => setText(e.target.value)} />
        <div className="row-actions">
          <button className="btn" type="submit" disabled={!text.trim() || send.isPending}>
            {send.isPending ? "Sending…" : "Send"}
          </button>
          {t.status === "closed" ? <span className="muted">Writing reopens the chat.</span> : null}
        </div>
      </form>
    </div>
  );
}

function OffersTab() {
  const { api } = useSession();
  const qc = useQueryClient();
  const [name, setName] = useState("");
  const [channel, setChannel] = useState<MessageChannel>("push");
  const [draft, setDraft] = useState<Draft>(emptyDraft);
  const [problem, setProblem] = useState<string | null>(null);
  const [note, setNote] = useState("");

  const audience = useQuery({
    queryKey: ["audience", channel],
    queryFn: async () => {
      const { data, error } = await api.notify.GET("/v1/notify/admin/audience", { params: { query: { channel } }, cache: "no-store" });
      if (!data) throw apiError(error, "Could not count");
      return data.people;
    },
  });
  const list = useQuery({
    queryKey: ["campaigns"],
    queryFn: async () => {
      const { data, error } = await api.notify.GET("/v1/notify/admin/campaigns", { cache: "no-store" });
      if (!data) throw apiError(error, "Could not load offers");
      return data.campaigns;
    },
    refetchInterval: (q) => (q.state.data?.some((c: Campaign) => c.status === "sending") ? 3000 : false),
  });
  const start = useMutation({
    mutationFn: async () => {
      const { data, error } = await api.notify.POST("/v1/notify/admin/campaigns", { body: { name: name.trim(), channel, content: campaignContent(draft) } });
      if (!data) throw apiError(error, "Could not send");
      return data;
    },
    onSuccess: () => {
      setNote(`Sending to ${audience.data ?? 0} people. It shows as sent below when done.`);
      setName("");
      setDraft(emptyDraft());
      void qc.invalidateQueries({ queryKey: ["campaigns"] });
    },
  });

  const submit = (e: FormEvent) => {
    e.preventDefault();
    setNote("");
    const p = campaignProblem(name, channel, draft);
    setProblem(p);
    if (p) return;
    if (!window.confirm(`Send "${name.trim()}" by ${CHANNELS.find((c) => c[0] === channel)?.[1]} to ${audience.data ?? 0} people? This can't be undone.`)) return;
    start.mutate();
  };
  const max = channel === "sms" || channel === "whatsapp" ? LIMITS.sms : LIMITS.body;

  return (
    <>
      <form className="card" onSubmit={submit}>
        <p className="muted">
          Offers go only to people who switched that channel on in the app. Each one carries a one-tap unsubscribe link (or, in the app, the Notifications
          screen). Write English; Bengali and Hindi are optional, and people who chose those languages get them.
        </p>
        <div className="field">
          <label htmlFor="cname">Name (only staff see this)</label>
          <input id="cname" value={name} onChange={(e) => setName(e.target.value)} placeholder="Rainy evening 20% off" />
        </div>
        <div className="field">
          <label htmlFor="chan">Send by</label>
          <select id="chan" value={channel} onChange={(e) => setChannel(e.target.value as MessageChannel)}>
            {CHANNELS.map(([k, label]) => (
              <option key={k} value={k}>
                {label}
              </option>
            ))}
          </select>
          <span className="muted">{audience.data === undefined ? "Counting…" : `${audience.data} people have this switched on.`}</span>
        </div>
        {LANGS.map(([lang, label]) => (
          <fieldset key={lang} className="lang">
            <legend>{label}</legend>
            {channel === "push" || channel === "email" ? (
              <div className="field">
                <label htmlFor={`t-${lang}`}>{channel === "email" ? "Subject" : "Title"}</label>
                <input
                  id={`t-${lang}`}
                  maxLength={LIMITS.title}
                  value={draft[lang].title}
                  onChange={(e) => setDraft({ ...draft, [lang]: { ...draft[lang], title: e.target.value } })}
                />
              </div>
            ) : null}
            <div className="field">
              <label htmlFor={`b-${lang}`}>
                Message <span className="muted">({draft[lang].body.length}/{max})</span>
              </label>
              <textarea
                id={`b-${lang}`}
                rows={3}
                maxLength={max}
                value={draft[lang].body}
                onChange={(e) => setDraft({ ...draft, [lang]: { ...draft[lang], body: e.target.value } })}
              />
            </div>
          </fieldset>
        ))}
        {problem ? <p className="bad-text">{problem}</p> : null}
        <ErrorNote error={start.error} />
        {note ? <p className="banner">{note}</p> : null}
        <button className="btn" type="submit" disabled={start.isPending || !audience.data}>
          {start.isPending ? "Starting…" : "Send offer"}
        </button>
        {audience.data === 0 ? <span className="muted"> Nobody has this channel switched on yet.</span> : null}
      </form>

      <h2>Sent offers</h2>
      <ErrorNote error={list.error} />
      {list.data?.length === 0 ? <Empty>No offers sent yet.</Empty> : null}
      {list.data?.length ? (
        <table className="grid">
          <thead>
            <tr>
              <th>Name</th>
              <th>By</th>
              <th className="num">People</th>
              <th>Status</th>
              <th>Started</th>
            </tr>
          </thead>
          <tbody>
            {list.data.map((c) => (
              <tr key={c.id}>
                <td>{c.name}</td>
                <td>{CHANNELS.find((x) => x[0] === c.channel)?.[1]}</td>
                <td className="num">{c.recipients}</td>
                <td>
                  <Pill value={c.status === "sent" ? "ok" : "sending"} label={c.status} />
                </td>
                <td>{when(c.created_at)}</td>
              </tr>
            ))}
          </tbody>
        </table>
      ) : null}
    </>
  );
}

function LogTab() {
  const { api } = useSession();
  const [user, setUser] = useState("");
  const [query, setQuery] = useState("");
  const [before, setBefore] = useState<number[]>([]);
  const cursor = before.at(-1);
  const log = useQuery({
    queryKey: ["message-log", query, cursor],
    queryFn: async () => {
      const q: { user_id?: string; before?: number } = {};
      if (query) q.user_id = query;
      if (cursor) q.before = cursor;
      const { data, error } = await api.notify.GET("/v1/notify/admin/messages", { params: { query: q }, cache: "no-store" });
      if (!data) throw apiError(error, "Could not load the log");
      return data.messages;
    },
  });
  const uuid = /^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$/i;

  return (
    <>
      <form
        className="filters"
        onSubmit={(e) => {
          e.preventDefault();
          setBefore([]);
          setQuery(uuid.test(user.trim()) ? user.trim() : "");
        }}
      >
        <input aria-label="User id" placeholder="User id (from All users)" value={user} onChange={(e) => setUser(e.target.value)} />
        <button className="btn btn-small" type="submit">
          Show
        </button>
        {user && !uuid.test(user.trim()) ? <span className="bad-text">That isn&apos;t a user id.</span> : null}
      </form>
      <p className="muted">
        &quot;Simulated&quot; means no provider is connected yet, so the message was only recorded here. &quot;Skipped&quot; means the person turned that
        kind of message off.
      </p>
      <ErrorNote error={log.error} />
      {log.data?.length === 0 ? <Empty>No messages.</Empty> : null}
      {log.data?.length ? (
        <table className="grid compact">
          <thead>
            <tr>
              <th>When</th>
              <th>By</th>
              <th>Kind</th>
              <th>Message</th>
              <th>Status</th>
            </tr>
          </thead>
          <tbody>
            {log.data.map((m) => (
              <tr key={m.id}>
                <td>{when(m.created_at)}</td>
                <td>{m.channel}</td>
                <td>{m.kind}</td>
                <td>
                  {m.title ? <div><strong>{m.title}</strong></div> : null}
                  {m.body}
                  {m.error ? <div className="bad-text">{m.error}</div> : null}
                </td>
                <td>
                  <Pill value={m.status === "sent" ? "ok" : m.status === "failed" ? "bad" : "info"} label={m.status} />
                </td>
              </tr>
            ))}
          </tbody>
        </table>
      ) : null}
      <div className="pager">
        <button className="btn btn-small" disabled={before.length === 0} onClick={() => setBefore(before.slice(0, -1))}>
          ‹ Newer
        </button>
        <button
          className="btn btn-small"
          disabled={!log.data || log.data.length < 100}
          onClick={() => log.data && setBefore([...before, log.data[log.data.length - 1]!.id])}
        >
          Older ›
        </button>
      </div>
    </>
  );
}
