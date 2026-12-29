"use client";

import type { Order, OrderStatus } from "@fd/api-client";
import { reorderLines } from "@fd/customer-core/reorder";
import type { MessageKey } from "@fd/i18n/format";
import { useQuery, useQueryClient } from "@tanstack/react-query";
import { useRouter } from "next/navigation";
import { useState } from "react";

import { useCart } from "./cart";
import { fail } from "./place";
import { mine, useSession } from "./session";

export const STEPS: OrderStatus[] = ["placed", "accepted", "ready", "picked_up", "delivered"];
export const STATUS_TEXT: Record<OrderStatus, MessageKey> = {
  awaiting_payment: "order.awaitingPayment",
  placed: "order.waiting",
  accepted: "order.preparing",
  ready: "order.ready",
  picked_up: "order.pickedUp",
  delivered: "order.delivered",
  rejected: "order.rejected",
  cancelled: "order.cancelled",
};
export const isOpen = (s: OrderStatus) => s !== "delivered" && s !== "rejected" && s !== "cancelled";
export const isTracking = (s: OrderStatus) => s === "accepted" || s === "ready" || s === "picked_up";

export function useOrder(id: string, every?: (o: Order) => number | false) {
  const { api } = useSession();
  return useQuery({
    queryKey: ["order", id],
    meta: mine,
    refetchInterval: (q) => (q.state.data && every ? every(q.state.data) : false),
    queryFn: async () => {
      const { data, error } = await api.orders.GET("/v1/orders/{id}", { params: { path: { id } } });
      if (error) fail(error);
      return data;
    },
  });
}

export function useWallet(enabled = true) {
  const { api } = useSession();
  return useQuery({
    queryKey: ["wallet"],
    meta: mine,
    enabled,
    queryFn: async () => (await api.orders.GET("/v1/wallet", { params: { query: {} } })).data?.balance_paise ?? 0,
  });
}

/** "Order again": today's menu and prices. Returns what couldn't be put in the cart. */
export function useReorder() {
  const { api } = useSession();
  const qc = useQueryClient();
  const router = useRouter();
  const [busy, setBusy] = useState(false);
  const [result, setResult] = useState<{ kind: "none" | "offline" } | { kind: "some"; names: string } | null>(null);
  async function reorder(o: Order) {
    setBusy(true);
    setResult(null);
    try {
      const page = await qc.fetchQuery({
        queryKey: ["restaurant", o.restaurant_id],
        staleTime: 60_000,
        queryFn: async () => {
          const { data, error } = await api.catalog.GET("/v1/restaurants/{id}", { params: { path: { id: o.restaurant_id } } });
          if (error) fail(error);
          return data;
        },
      });
      const { items, missing } = reorderLines(o, page);
      if (!items.length) return setResult({ kind: "none" });
      useCart.getState().replace({ restaurant: { id: o.restaurant_id, name: o.restaurant_name }, items });
      if (missing.length) setResult({ kind: "some", names: missing.join(", ") });
      else router.push("/cart");
    } catch {
      setResult({ kind: "offline" });
    } finally {
      setBusy(false);
    }
  }
  return { reorder, busy, result };
}
