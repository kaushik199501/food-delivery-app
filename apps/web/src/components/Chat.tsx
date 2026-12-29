"use client";

import type { ChatThread } from "@fd/api-client";
import { confirmSent, lastId, markFailed, mergeMessages, type Shown } from "@fd/customer-core/messages";
import Link from "next/link";
import { useCallback, useEffect, useRef, useState } from "react";

import { useI18n } from "@/lib/i18n";
import { useSocket } from "@/lib/realtime";
import { useSession } from "@/lib/session";

import { NeedLogin } from "./NeedLogin";
import { Button, Spinner } from "./ui";

/** A conversation with the rider (order:<id>) or with our support team (support:me). */
export function Chat({ thread }: { thread: string }) {
  return (
    <NeedLogin>
      <Conversation key={thread} thread={thread} />
    </NeedLogin>
  );
}

/** Loads the thread, listens for more (polling every 15 s as a safety net) and shows what you send straight away. */
function useChat(thread: string) {
  const { api } = useSession();
  const [messages, setMessages] = useState<Shown[]>([]);
  const [info, setInfo] = useState<Pick<ChatThread, "can_write" | "thread"> | null>(null);
  const [error, setError] = useState<string | null>(null);
  const have = useRef<Shown[]>([]);
  const canonical = useRef(thread);
  const temp = useRef(-1);

  const update = useCallback((fn: (m: Shown[]) => Shown[]) => {
    have.current = fn(have.current);
    setMessages(have.current);
  }, []);
  const fetchNew = useCallback(async () => {
    try {
      const { data, error: e } = await api.notify.GET("/v1/notify/chat/{thread}", { params: { path: { thread }, query: { after: lastId(have.current) } } });
      setError(e ? e.error.code : null);
      if (!data) return;
      canonical.current = data.thread;
      setInfo({ can_write: data.can_write, thread: data.thread });
      update((m) => mergeMessages(m, data.messages));
    } catch {
      setError("offline");
    }
  }, [api, thread, update]);

  useEffect(() => {
    const first = setTimeout(() => void fetchNew(), 0);
    const poll = setInterval(() => void fetchNew(), 15_000);
    return () => {
      clearTimeout(first);
      clearInterval(poll);
    };
  }, [fetchNew]);
  useSocket(true, (s) => {
    s.on("connect", () => void fetchNew());
    s.on("chat:message", (e: { thread: string }) => e.thread === canonical.current && void fetchNew());
  });

  async function send(body: string, retryOf?: number) {
    const id = retryOf ?? temp.current--;
    const draft: Shown = { id, sender_role: "customer", mine: true, body, at: new Date().toISOString(), pending: true };
    update((m) => (retryOf ? m.map((x) => (x.id === id ? draft : x)) : [...m, draft]));
    const { data, error: e } = await api.notify.POST("/v1/notify/chat/{thread}", { params: { path: { thread } }, body: { body } }).catch(() => ({ data: undefined, error: undefined }));
    if (data) return update((m) => confirmSent(m, id, data));
    update((m) => markFailed(m, id));
    if (e?.error.code === "chat_closed") setInfo((i) => (i ? { ...i, can_write: false } : i));
  }
  return { messages, info, error, send };
}

function Conversation({ thread }: { thread: string }) {
  const { t, date } = useI18n();
  const { messages, info, error, send } = useChat(thread);
  const [text, setText] = useState("");
  const log = useRef<HTMLDivElement>(null);
  const support = thread.startsWith("support:");

  useEffect(() => {
    log.current?.scrollTo({ top: log.current.scrollHeight });
  }, [messages]);

  const submit = () => {
    const body = text.trim();
    if (!body) return;
    setText("");
    void send(body);
  };

  return (
    <div className="wrap narrow">
      <div className="chat" style={{ paddingBlock: 20 }}>
        <div>
          {support ? null : <Link href={`/orders/${thread.slice(6)}`}>{t("web.backToOrder")}</Link>}
          <h1>{t(support ? "chat.supportTitle" : "chat.riderTitle")}</h1>
          <p className="muted">{t(support ? "chat.supportHint" : "chat.riderHint")}</p>
        </div>
        {error === "forbidden" || error === "not_found" ? (
          <p className="bad" role="alert">
            {t("chat.unavailable")}
          </p>
        ) : !info ? (
          error ? (
            <p role="alert">{t("common.offline")}</p>
          ) : (
            <Spinner />
          )
        ) : (
          <div className="chat-log" ref={log} role="log" aria-live="polite" tabIndex={0} aria-label={t(support ? "chat.supportTitle" : "chat.riderTitle")}>
            {messages.length ? null : <p className="muted">{t(support ? "chat.supportEmpty" : "chat.riderEmpty")}</p>}
            {messages.map((m) => (
              <div key={m.id} className={m.mine ? "bubble mine" : "bubble"}>
                {m.mine ? null : <small className="muted">{t(m.sender_role === "support" ? "chat.fromSupport" : "chat.fromRider")}</small>}
                <div>{m.body}</div>
                {m.failed ? (
                  <Button kind="link" onClick={() => void send(m.body, m.id)}>
                    {t("chat.failed")}
                  </Button>
                ) : (
                  <small className="muted">{m.pending ? t("chat.sending") : date(m.at, { hour: "numeric", minute: "2-digit" })}</small>
                )}
              </div>
            ))}
          </div>
        )}
        {info && !info.can_write ? (
          <p className="muted">{t("chat.closed")}</p>
        ) : info ? (
          <form
            className="row"
            style={{ flexWrap: "nowrap" }}
            onSubmit={(e) => {
              e.preventDefault();
              submit();
            }}
          >
            <textarea
              className="input grow"
              style={{ minHeight: 50 }}
              rows={1}
              value={text}
              maxLength={1000}
              placeholder={t("chat.placeholder")}
              aria-label={t("chat.placeholder")}
              onChange={(e) => setText(e.target.value)}
              onKeyDown={(e) => {
                if (e.key === "Enter" && !e.shiftKey && !e.nativeEvent.isComposing) {
                  e.preventDefault();
                  submit();
                }
              }}
            />
            <Button type="submit" disabled={!text.trim()}>
              {t("chat.send")}
            </Button>
          </form>
        ) : null}
      </div>
    </div>
  );
}
