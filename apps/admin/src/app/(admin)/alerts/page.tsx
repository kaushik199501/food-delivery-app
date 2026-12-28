"use client";

import type { RestaurantAlert } from "@fd/api-client";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import Link from "next/link";

import { Empty, ErrorNote, when } from "@/components/ui";
import { alertText, sortAlerts } from "@/lib/alerts";
import { useSession } from "@/lib/session";

const KEY = ["restaurant-alerts"];

/**
 * Restaurant alerts (#29): kitchens that keep missing orders. Ops is told
 * first (Settings → Restaurants that don't answer sets when), then the
 * restaurant is paused. Mark an alert handled once you've spoken to them.
 */
export default function AlertsPage() {
  const { api } = useSession();
  const qc = useQueryClient();
  const list = useQuery({
    queryKey: KEY,
    queryFn: async () => {
      const { data } = await api.orders.GET("/v1/admin/restaurant-alerts", { cache: "no-store" });
      if (!data) throw new Error("Could not load alerts");
      return sortAlerts(data);
    },
    refetchInterval: 30_000,
  });

  // Optimistic: the alert leaves the list at once and comes back if refused.
  const resolve = useMutation({
    mutationFn: async (id: number) => {
      const { error } = await api.orders.POST("/v1/admin/restaurant-alerts/{id}/resolve", { params: { path: { id } } });
      if (error) throw new Error(error.error.message);
    },
    onMutate: async (id) => {
      await qc.cancelQueries({ queryKey: KEY });
      const before = qc.getQueryData<RestaurantAlert[]>(KEY);
      qc.setQueryData<RestaurantAlert[]>(KEY, (l) => l?.filter((a) => a.id !== id));
      return { before };
    },
    onError: (_e, _v, c) => qc.setQueryData(KEY, c?.before),
    onSettled: () => qc.invalidateQueries({ queryKey: KEY }),
  });

  return (
    <main>
      <h1>Restaurant alerts</h1>
      <p className="muted">
        Kitchens that didn&apos;t accept orders in time. Those orders were already rejected and the customers refunded. Call the restaurant, then mark
        the alert handled. <Link href="/settings#restaurant_ops">Change when alerts and pauses happen</Link>.
      </p>
      <ErrorNote error={list.error ?? resolve.error} />
      {list.isPending && <p className="muted">Loading…</p>}
      {list.data?.length === 0 && <Empty>No restaurants are missing orders. Nice.</Empty>}
      {list.data?.map((a) => (
        <section key={a.id} className="panel">
          <h2>
            <Link href={`/restaurants/${a.restaurant_id}`}>{a.restaurant_name}</Link> ·{" "}
            <span className={a.kind === "paused" ? "bad-text" : "muted"}>{a.kind === "paused" ? "Paused" : "Missing orders"}</span> ·{" "}
            <span className="muted">{when(a.created_at)}</span>
          </h2>
          <p>{alertText(a)}</p>
          <div className="actions">
            <button className="btn btn-primary" onClick={() => resolve.mutate(a.id)}>
              Handled
            </button>
          </div>
        </section>
      ))}
    </main>
  );
}
