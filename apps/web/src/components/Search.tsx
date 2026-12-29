"use client";

import type { DietFilter, SearchResult } from "@fd/api-client";
import { dietFacts, dietParam } from "@fd/customer-core/diet";
import { addRecent, parseRecent } from "@fd/customer-core/discovery";
import { useQuery } from "@tanstack/react-query";
import Link from "next/link";
import { useEffect, useState, useSyncExternalStore } from "react";

import { useI18n } from "@/lib/i18n";
import { usePlace } from "@/lib/place";
import { useSession } from "@/lib/session";
import { restaurantPath } from "@/lib/urls";

import { CartBar } from "./CartBar";
import { DietChips } from "./DietChips";
import { Icon } from "./icons";
import { AdCard, ClosedNote, Rating, RestaurantCard } from "./RestaurantCard";
import { Button, Retry, Spinner, VegMark } from "./ui";

// Recent searches stay in this browser only.
const KEY = "fd.recent.v1";
const listeners = new Set<() => void>();
const recentStore = {
  read: () => {
    try {
      return localStorage.getItem(KEY) ?? "";
    } catch {
      return ""; // storage can be blocked; searching still works
    }
  },
  write: (list: string[]) => {
    try {
      if (list.length) localStorage.setItem(KEY, JSON.stringify(list));
      else localStorage.removeItem(KEY);
    } catch {
      return;
    }
    listeners.forEach((f) => f());
  },
  subscribe: (f: () => void) => {
    listeners.add(f);
    return () => listeners.delete(f);
  },
};

/** Dishes and restaurants as you type. A dish opens its restaurant at that dish. */
export function Search({ initial, initialDiets }: { initial: string; initialDiets: DietFilter[] }) {
  const { t, money } = useI18n();
  const { api } = useSession();
  const { place } = usePlace();
  const [text, setText] = useState(initial);
  const [q, setQ] = useState(initial.trim());
  const [diets, setDiets] = useState(initialDiets);
  const diet = dietParam(diets);
  const recent = parseRecent(useSyncExternalStore(recentStore.subscribe, recentStore.read, () => ""));
  const lat = Number(place.lat.toFixed(3));
  const lng = Number(place.lng.toFixed(3));

  useEffect(() => {
    const id = setTimeout(() => {
      const next = text.trim();
      setQ(next);
      const params = new URLSearchParams({ ...(next ? { q: next } : {}), ...(diet ? { diet } : {}) }).toString();
      // The address keeps the search, so Back from a restaurant returns here.
      window.history.replaceState(null, "", params ? `/search?${params}` : "/search");
    }, 300);
    return () => clearTimeout(id);
  }, [text, diet]);

  const remember = () => recentStore.write(addRecent(recent, q));

  // With a diet chosen, nothing needs to be typed: it lists what fits nearby.
  const active = q.length >= 2 || (!q && diet !== "");
  const res = useQuery({
    queryKey: ["search", lat, lng, q.toLowerCase(), diet],
    enabled: active,
    staleTime: 60_000,
    placeholderData: (prev) => prev,
    queryFn: async (): Promise<SearchResult> => {
      const { data } = await api.catalog.GET("/v1/search", { params: { query: { lat, lng, ...(q ? { q } : {}), ...(diet ? { diet } : {}) } } });
      if (!data) throw new Error("search");
      return data;
    },
  });
  const data = active ? res.data : undefined;

  return (
    <div className="wrap page stack-lg">
      <h1 className="sr">{t("home.search")}</h1>
      <form
        role="search"
        onSubmit={(e) => {
          e.preventDefault();
          recentStore.write(addRecent(recent, text));
        }}
      >
        <label className="search-link" style={{ border: "2px solid var(--ink)", minHeight: 58 }}>
          <Icon name="search" />
          <span className="sr">{t("search.placeholder")}</span>
          <input
            type="search"
            className="grow"
            style={{ border: 0, outline: 0, background: "none", color: "var(--ink)", fontSize: "1.15rem" }}
            autoFocus
            value={text}
            maxLength={60}
            placeholder={t("search.placeholder")}
            onChange={(e) => setText(e.target.value)}
          />
        </label>
      </form>
      <DietChips value={diets} onChange={setDiets} />

      {!active ? (
        recent.length ? (
          <section className="stack">
            <div className="between">
              <h2>{t("search.recent")}</h2>
              <Button kind="link" onClick={() => recentStore.write([])}>
                {t("search.clearRecent")}
              </Button>
            </div>
            <ul className="rows">
              {recent.map((s) => (
                <li key={s} className="between">
                  <button type="button" className="link grow" style={{ textDecoration: "none", minHeight: 48 }} onClick={() => setText(s)}>
                    {s}
                  </button>
                  <button type="button" className="icon-btn" aria-label={t("search.forget", { query: s })} onClick={() => recentStore.write(recent.filter((x) => x !== s))}>
                    <Icon name="close" size={18} />
                  </button>
                </li>
              ))}
            </ul>
          </section>
        ) : (
          <p className="muted">{t("search.hint")}</p>
        )
      ) : res.isError ? (
        <Retry onRetry={() => void res.refetch()} />
      ) : !data ? (
        <Spinner />
      ) : !data.restaurants.length && !data.dishes.length ? (
        <p role="status">{diet ? t("diet.none") : t("home.searchEmpty", { query: q })}</p>
      ) : (
        <>
          {data.ads.length ? (
            <div className="grid">
              {data.ads.map((a) => (
                <AdCard key={a.restaurant.id} ad={a} onOpen={remember} />
              ))}
            </div>
          ) : null}
          {data.restaurants.length ? (
            <section className="stack">
              <h2>{t("search.restaurants")}</h2>
              <div className="grid">
                {data.restaurants.slice(0, 8).map((r) => (
                  <RestaurantCard key={r.id} r={r} onOpen={remember} />
                ))}
              </div>
            </section>
          ) : null}
          {data.dishes.length ? (
            <section className="stack">
              <h2>{t("search.dishes")}</h2>
              <div className="grid">
                {data.dishes.map((g) => (
                  <div key={g.restaurant.id} className="stack" style={{ gap: 4 }}>
                    <div className="between">
                      <h3 className="clip">
                        <Link href={restaurantPath(g.restaurant)} onClick={remember}>
                          {g.restaurant.name}
                        </Link>
                      </h3>
                      <Rating value={g.restaurant.rating} />
                    </div>
                    <p className="muted">{t("restaurant.deliveryTime", { minutes: g.restaurant.eta_minutes })}</p>
                    <ClosedNote r={g.restaurant} />
                    <ul className="rows">
                      {g.dishes.map((d) => (
                        <li key={d.id}>
                          <Link className="between" style={{ minHeight: 48, textDecoration: "none" }} href={restaurantPath(g.restaurant, d.id)} onClick={remember}>
                            <span className="grow">
                              <VegMark veg={d.is_veg} /> {d.name}
                              {diet && dietFacts(t, d).length ? (
                                <span className="muted small" style={{ display: "block" }}>
                                  {dietFacts(t, d).join(", ")}
                                </span>
                              ) : null}
                            </span>
                            <span className={d.is_available ? "" : "muted"}>
                              {d.is_available ? `${d.has_options ? `${t("dish.from")} ` : ""}${money(d.price_paise)}` : t("restaurant.unavailable")}
                            </span>
                          </Link>
                        </li>
                      ))}
                    </ul>
                  </div>
                ))}
              </div>
            </section>
          ) : null}
        </>
      )}
      <CartBar />
    </div>
  );
}
