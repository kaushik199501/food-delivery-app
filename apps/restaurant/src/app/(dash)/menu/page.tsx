"use client";

import type { RestaurantPage } from "@fd/api-client";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { useMemo, useState } from "react";

import { useI18n } from "@/lib/i18n";
import { useRestaurant } from "@/lib/restaurant";
import { fetchRestaurantPage } from "@/lib/restaurantPage";
import { useSession } from "@/lib/session";

export default function MenuPage() {
  const { api } = useSession();
  const { t, money } = useI18n();
  const restaurant = useRestaurant();
  const qc = useQueryClient();
  const key = ["restaurant", restaurant.id];
  const [q, setQ] = useState("");
  const [onlyOff, setOnlyOff] = useState(false);

  // Same cache entry as the top bar, so the menu shows up instantly.
  const page = useQuery({
    queryKey: key,
    queryFn: () => fetchRestaurantPage(api, restaurant.id),
  });

  const toggle = useMutation({
    mutationFn: async ({ itemID, available }: { itemID: string; available: boolean }) => {
      const { error } = await api.catalog.PUT("/v1/restaurants/{id}/items/{itemID}/availability", {
        params: { path: { id: restaurant.id, itemID } },
        body: { available },
      });
      if (error) throw new Error(error.error.message);
    },
    onMutate: async ({ itemID, available }) => {
      await qc.cancelQueries({ queryKey: key });
      const before = qc.getQueryData<RestaurantPage>(key);
      qc.setQueryData<RestaurantPage>(key, (old) =>
        old
          ? {
              ...old,
              menu: old.menu.map((c) => ({ ...c, items: c.items.map((i) => (i.id === itemID ? { ...i, is_available: available } : i)) })),
            }
          : old,
      );
      return { before };
    },
    onError: (_e, _v, ctx) => qc.setQueryData(key, ctx?.before),
    onSettled: () => qc.invalidateQueries({ queryKey: key }),
  });

  const menu = useMemo(() => {
    const needle = q.trim().toLowerCase();
    return (page.data?.menu ?? [])
      .map((c) => ({
        ...c,
        items: c.items.filter((i) => (!needle || i.name.toLowerCase().includes(needle)) && (!onlyOff || !i.is_available)),
      }))
      .filter((c) => c.items.length > 0);
  }, [page.data, q, onlyOff]);
  const offCount = (page.data?.menu ?? []).reduce((n, c) => n + c.items.filter((i) => !i.is_available).length, 0);

  return (
    <main className="page">
      <h1 style={{ marginTop: 0 }}>{t("rest.menu.title")}</h1>
      <p className="muted">{t("rest.menu.hint")}</p>
      <div style={{ display: "flex", gap: 12, flexWrap: "wrap", alignItems: "center", margin: "12px 0" }}>
        <input
          type="search"
          className="search"
          placeholder={t("rest.menu.search")}
          aria-label={t("rest.menu.search")}
          value={q}
          onChange={(e) => setQ(e.target.value)}
        />
        <label className="check">
          <input type="checkbox" checked={onlyOff} onChange={(e) => setOnlyOff(e.target.checked)} />
          {t("rest.menu.onlyOff", { count: offCount })}
        </label>
      </div>
      {toggle.isError && (
        <div className="banner banner-warn" role="alert">
          {t("common.error")}
        </div>
      )}
      {page.isLoading && <p className="muted">{t("common.wait")}</p>}
      {page.isError && <p className="error">{t("common.error")}</p>}
      {!page.isLoading && menu.length === 0 && <p className="muted">{t("rest.menu.none")}</p>}
      {menu.map((c) => (
        <section key={c.id}>
          <h2 className="menu-cat">{c.name}</h2>
          <ul style={{ listStyle: "none", padding: 0, margin: 0 }}>
            {c.items.map((i) => (
              <li key={i.id} className={i.is_available ? "menu-row" : "menu-row off"}>
                <span className={i.is_veg ? "veg" : "veg non"} aria-label={i.is_veg ? t("restaurant.veg") : t("restaurant.nonVeg")} />
                <span className="title">{i.name}</span>
                <span className="muted">{money(i.price_paise)}</span>
                <button
                  className="switch"
                  role="switch"
                  aria-checked={i.is_available}
                  aria-label={i.name}
                  onClick={() => toggle.mutate({ itemID: i.id, available: !i.is_available })}
                  style={{ background: "none", border: 0 }}
                >
                  <span className="track" />
                  {i.is_available ? t("rest.menu.inStock") : t("rest.menu.outOfStock")}
                </button>
              </li>
            ))}
          </ul>
        </section>
      ))}
    </main>
  );
}
