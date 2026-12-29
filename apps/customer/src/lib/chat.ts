import type { ChatThread } from "@fd/api-client";
import { useCallback, useEffect, useRef, useState } from "react";
import { io } from "socket.io-client";

import { config } from "./config";
import { confirmSent, lastId, markFailed, mergeMessages, type Shown } from "@fd/customer-core/messages";
import { api, useSession } from "./session";

/**
 * One conversation: loads it, listens for new messages over the socket
 * (polling every 15 s as a safety net), and sends with the message shown
 * straight away (marked failed, with a retry, if the server says no).
 */
export function useChat(thread: string) {
  const signedIn = useSession((s) => s.tokens !== null);
  const [messages, setMessages] = useState<Shown[]>([]);
  const [info, setInfo] = useState<Pick<ChatThread, "can_write" | "kind" | "thread"> | null>(null);
  const [error, setError] = useState<string | null>(null);
  const [loading, setLoading] = useState(true);
  const have = useRef<Shown[]>([]);
  const canonical = useRef(thread);
  const temp = useRef(-1);

  const update = useCallback((fn: (m: Shown[]) => Shown[]) => {
    have.current = fn(have.current);
    setMessages(have.current);
  }, []);

  const fetchNew = useCallback(async () => {
    const { data, error: err } = await api.notify.GET("/v1/notify/chat/{thread}", {
      params: { path: { thread }, query: { after: lastId(have.current) } },
    });
    setLoading(false);
    if (err) {
      setError(err.error.code);
      return;
    }
    setError(null);
    canonical.current = data.thread;
    setInfo({ can_write: data.can_write, kind: data.kind, thread: data.thread });
    update((m) => mergeMessages(m, data.messages));
  }, [thread, update]);

  useEffect(() => {
    have.current = [];
    setMessages([]);
    setLoading(true);
    void fetchNew();
    const poll = setInterval(() => void fetchNew(), 15_000);
    if (!signedIn) return () => clearInterval(poll);
    const socket = io(config.realtimeUrl, {
      auth: (cb) => cb({ token: useSession.getState().tokens?.access_token ?? "" }),
      transports: ["websocket"],
    });
    socket.on("connect", () => void fetchNew());
    socket.on("chat:message", (e: { thread: string }) => {
      if (e.thread === canonical.current) void fetchNew();
    });
    return () => {
      clearInterval(poll);
      socket.disconnect();
    };
  }, [fetchNew, signedIn]);

  const send = useCallback(
    async (body: string, retryOf?: number) => {
      const text = body.trim();
      if (!text) return;
      const id = retryOf ?? temp.current--;
      const draft: Shown = { id, sender_role: "customer", mine: true, body: text, at: new Date().toISOString(), pending: true };
      update((m) => (retryOf ? m.map((x) => (x.id === id ? draft : x)) : [...m, draft]));
      const { data, error: err } = await api.notify.POST("/v1/notify/chat/{thread}", { params: { path: { thread } }, body: { body: text } });
      if (err || !data) {
        update((m) => markFailed(m, id));
        if (err?.error.code === "chat_closed") setInfo((i) => (i ? { ...i, can_write: false } : i));
        return;
      }
      update((m) => confirmSent(m, id, data));
    },
    [thread, update],
  );

  return { messages, info, error, loading, send, refresh: fetchNew };
}
