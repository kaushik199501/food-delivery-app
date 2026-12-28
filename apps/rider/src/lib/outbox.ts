import * as SecureStore from "expo-secure-store";
import { useEffect } from "react";
import { AppState } from "react-native";
import { create } from "zustand";

import { enqueue, isNetworkError, outcomeOf, type QueuedAction, type SendResult } from "./queue";
import { api } from "./session";

const KEY = "rider.outbox.v1";

type Problem = { orderId: string; code: string; reason: string };

type OutboxState = {
  queue: QueuedAction[];
  /** Updates the server refused for good, shown to the rider once. */
  problems: Problem[];
  loaded: boolean;
  load: () => Promise<void>;
  add: (a: QueuedAction) => Promise<void>;
  dismiss: (orderId: string) => void;
  flush: () => Promise<void>;
};

async function save(queue: QueuedAction[]) {
  await SecureStore.setItemAsync(KEY, JSON.stringify(queue)).catch(() => undefined);
}

async function send(a: QueuedAction): Promise<SendResult> {
  try {
    const res =
      a.kind === "deliver"
        ? await api.orders.POST("/v1/orders/{id}/deliver", { params: { path: { id: a.orderId } }, body: { otp: a.otp } })
        : await api.dispatch.POST("/v1/dispatch/rider/trips/{orderID}/unreachable/call", { params: { path: { orderID: a.orderId } } });
    const code = (res.error as { error?: { code?: string } } | undefined)?.error?.code;
    return { status: res.response.status, code };
  } catch (e) {
    if (isNetworkError(e)) return { networkError: true };
    throw e;
  }
}

let flushing = false;

/** The rider's queued updates, kept in secure storage so a restart doesn't lose them. */
export const useOutbox = create<OutboxState>((set, get) => ({
  queue: [],
  problems: [],
  loaded: false,
  load: async () => {
    const raw = await SecureStore.getItemAsync(KEY).catch(() => null);
    set({ queue: raw ? (JSON.parse(raw) as QueuedAction[]) : [], loaded: true });
  },
  add: async (a) => {
    const queue = enqueue(get().queue, a);
    set({ queue });
    await save(queue);
  },
  dismiss: (orderId) => set({ problems: get().problems.filter((p) => p.orderId !== orderId) }),
  flush: async () => {
    if (flushing || get().queue.length === 0) return;
    flushing = true;
    try {
      for (const a of get().queue) {
        const r = await send(a);
        const out = outcomeOf(r);
        if (out === "retry") break; // still offline: keep the rest in order
        const queue = get().queue.filter((q) => q !== a);
        const problems =
          out === "rejected" && a.kind === "deliver"
            ? [...get().problems, { orderId: a.orderId, code: a.code, reason: "code" in r ? (r.code ?? "") : "" }]
            : get().problems;
        set({ queue, problems });
        await save(queue);
      }
    } finally {
      flushing = false;
    }
  },
}));

/** Sends queued updates every 15 seconds and whenever the app comes back to the screen. */
export function useOutboxSync(onSent?: () => void) {
  useEffect(() => {
    const o = useOutbox.getState();
    void o.load().then(() => o.flush());
    const run = () => {
      const before = useOutbox.getState().queue.length;
      void useOutbox
        .getState()
        .flush()
        .then(() => {
          if (useOutbox.getState().queue.length < before) onSent?.();
        });
    };
    const id = setInterval(run, 15_000);
    const sub = AppState.addEventListener("change", (s) => s === "active" && run());
    return () => {
      clearInterval(id);
      sub.remove();
    };
  }, [onSent]);
}
