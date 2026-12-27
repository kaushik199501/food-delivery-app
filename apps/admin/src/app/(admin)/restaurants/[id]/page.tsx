"use client";

import type { RestaurantPage } from "@fd/api-client";
import { useInvalidate, useOne } from "@refinedev/core";
import { useMutation, useQueryClient } from "@tanstack/react-query";
import Link from "next/link";
import { useParams } from "next/navigation";

import { ErrorNote, rupees } from "@/components/ui";
import { useSession } from "@/lib/session";

type PageWithId = RestaurantPage & { id: string };

export default function RestaurantShow() {
  const { id } = useParams<{ id: string }>();
  const { api } = useSession();
  const qc = useQueryClient();
  const invalidate = useInvalidate();
  const { query } = useOne<PageWithId>({ resource: "restaurants", id });
  const page = query.data?.data;

  // Optimistic stock switch: flip in the cached page, roll back on failure.
  const stock = useMutation({
    mutationFn: async ({ itemID, available }: { itemID: string; available: boolean }) => {
      const { error } = await api.catalog.PUT("/v1/restaurants/{id}/items/{itemID}/availability", {
        params: { path: { id, itemID } },
        body: { available },
      });
      if (error) throw new Error(error.error.message);
    },
    onMutate: async ({ itemID, available }) => {
      const keys = qc.getQueryCache().findAll({ predicate: (q) => JSON.stringify(q.queryKey).includes(id) });
      const before = keys.map((k) => [k.queryKey, k.state.data] as const);
      for (const k of keys) {
        qc.setQueryData(k.queryKey, (old: { data?: PageWithId } | undefined) =>
          old?.data?.menu
            ? { ...old, data: { ...old.data, menu: old.data.menu.map((c) => ({ ...c, items: c.items.map((i) => (i.id === itemID ? { ...i, is_available: available } : i)) })) } }
            : old,
        );
      }
      return { before };
    },
    onError: (_e, _v, ctx) => ctx?.before.forEach(([k, d]) => qc.setQueryData(k, d)),
    onSettled: () => void invalidate({ resource: "restaurants", id, invalidates: ["detail"] }),
  });

  if (query.isLoading) return <p className="muted">Loading…</p>;
  if (!page) return <ErrorNote error={query.error ?? { message: "Restaurant not found" }} />;
  const r = page.restaurant;

  return (
    <>
      <p>
        <Link href="/restaurants">‹ Restaurants</Link>
      </p>
      <h1>{r.name}</h1>
      <p className="muted">
        {r.address} · {r.cuisines.join(", ")} · {rupees(r.avg_cost_for_two_paise)} for two · prep {r.prep_time_minutes} min ·{" "}
        {r.is_accepting_orders ? "taking orders" : "paused"}
      </p>
      <p>
        <Link href={`/orders?filters[0][field]=restaurant_id&filters[0][operator]=eq&filters[0][value]=${r.id}`}>See this restaurant&apos;s orders</Link>
      </p>
      <ErrorNote error={stock.error} />
      {page.menu.map((c) => (
        <section key={c.id} className="panel">
          <h2>{c.name}</h2>
          <table className="grid compact">
            <tbody>
              {c.items.map((i) => (
                <tr key={i.id} className={i.is_available ? "" : "off"}>
                  <td>
                    <span className={i.is_veg ? "veg" : "veg non"} aria-label={i.is_veg ? "Veg" : "Non-veg"} /> {i.name}
                  </td>
                  <td className="num">{rupees(i.price_paise)}</td>
                  <td style={{ width: 170 }}>
                    <button
                      className="switch"
                      role="switch"
                      aria-checked={i.is_available}
                      aria-label={`${i.name} in stock`}
                      onClick={() => stock.mutate({ itemID: i.id, available: !i.is_available })}
                    >
                      <span className="track" />
                      {i.is_available ? "In stock" : "Out of stock"}
                    </button>
                  </td>
                </tr>
              ))}
            </tbody>
          </table>
        </section>
      ))}
    </>
  );
}
