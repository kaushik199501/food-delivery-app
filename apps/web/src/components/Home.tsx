"use client";

import type { Banner, HomeFeed, OfferBadges } from "@fd/api-client";
import { zoneDelayText } from "@fd/customer-core/delays";
import { DIETS } from "@fd/customer-core/diet";
import { activeCount, bannerAction, cuisineLabel, filterQuery, type ListFilters, NO_FILTERS, SORTS } from "@fd/customer-core/discovery";
import { homeRow } from "@fd/customer-core/favourites";
import { hasOwnOffer } from "@fd/customer-core/offers";
import type { MessageKey } from "@fd/i18n/format";
import { useQuery } from "@tanstack/react-query";
import { useRouter } from "next/navigation";
import { useRef, useState, type ReactNode } from "react";

import { useFavourites } from "@/lib/favourites";
import { useI18n } from "@/lib/i18n";
import { useOfferBadges } from "@/lib/offers";
import { usePlace } from "@/lib/place";
import type { RestaurantList } from "@/lib/server";
import { useSession } from "@/lib/session";

import { CartBar } from "./CartBar";
import { DietChips } from "./DietChips";
import { Plate } from "./Plate";
import { AdCard, RestaurantCard } from "./RestaurantCard";
import { Button, Retry, Spinner, VegMark } from "./ui";

const greeting = (hour: number): MessageKey =>
  hour >= 5 && hour < 11 ? "web.hero.morning" : hour >= 11 && hour < 16 ? "web.hero.lunch" : hour >= 16 && hour < 19 ? "web.hero.evening" : "web.hero.dinner";

/** Home: the hour's greeting, plates to pick a cuisine from, then every restaurant with filters. */
export function Home({
  at,
  feed: feed0,
  list: list0,
  offers,
  hour,
}: {
  at: { lat: number; lng: number };
  feed: HomeFeed | null;
  list: RestaurantList | null;
  offers: OfferBadges | null;
  hour: number;
}) {
  const { t } = useI18n();
  const { api } = useSession();
  const { place, setPicking } = usePlace();
  const router = useRouter();
  const [filters, setFilters] = useState<ListFilters>(NO_FILTERS);
  const listTop = useRef<HTMLElement>(null);

  const lat = Number(place.lat.toFixed(3));
  const lng = Number(place.lng.toFixed(3));
  // What the server rendered is for `at`; anywhere else is fetched here.
  const here = lat === at.lat && lng === at.lng;
  const query = filterQuery(filters);

  const feed = useQuery({
    queryKey: ["home", lat, lng],
    initialData: here ? (feed0 ?? undefined) : undefined,
    staleTime: 60_000,
    queryFn: async (): Promise<HomeFeed> => {
      const { data } = await api.catalog.GET("/v1/home", { params: { query: { lat, lng } } });
      if (!data) throw new Error("home");
      return data;
    },
  });
  const list = useQuery({
    queryKey: ["restaurants", lat, lng, query],
    initialData: here && Object.keys(query).length === 0 ? (list0 ?? undefined) : undefined,
    staleTime: 30_000,
    placeholderData: (prev) => prev, // keep the old list while a filter changes
    queryFn: async (): Promise<RestaurantList> => {
      const { data } = await api.catalog.GET("/v1/restaurants", { params: { query: { lat, lng, ...query } } });
      if (!data) throw new Error("restaurants");
      return data;
    },
  });
  const badges = useOfferBadges(offers).data;
  const saved = homeRow(useFavourites().data);

  const zone = list.data?.zone ?? feed.data?.zone;
  const all = list.data?.restaurants ?? [];
  // The server's filters run there; "Offers" is checked here against the offer list.
  const shown = filters.offers ? all.filter((r) => hasOwnOffer(badges, r.id)) : all;
  const filtering = activeCount(filters) > 0;
  const [dieting, setDieting] = useState(false);
  const set = (patch: Partial<ListFilters>) => setFilters((f) => ({ ...f, ...patch }));
  const jump = (f: ListFilters) => {
    setFilters(f);
    listTop.current?.scrollIntoView();
  };

  function tapBanner(b: Banner) {
    const a = bannerAction(b);
    if (a.kind === "restaurant") router.push(`/restaurant/${a.id}`);
    else if (a.kind === "search") router.push(`/search?q=${encodeURIComponent(a.q)}`);
    else jump(a.filters);
  }

  return (
    <>
      <section className="hero">
        <div className="wrap">
          <h1>{t(greeting(hour))}</h1>
          {feed.data?.cuisines.length ? (
            <div className="plates" role="group" aria-label={t("home.whatsOnYourMind")}>
              {feed.data.cuisines.map((c) => (
                <button
                  key={c.name}
                  type="button"
                  className="plate-btn"
                  aria-pressed={filters.cuisine === c.name}
                  onClick={() => jump({ ...NO_FILTERS, cuisine: filters.cuisine === c.name ? undefined : c.name })}
                >
                  <Plate cuisines={[c.name]} />
                  <span>{cuisineLabel(t, c.name)}</span>
                </button>
              ))}
            </div>
          ) : null}
        </div>
      </section>

      <div className="wrap page stack-lg">
        {zone?.status === "paused" ? (
          <div className="notice" role="status">
            <strong>{t("zone.pausedTitle", { zone: zone.name ?? "" })}</strong>
            <p>{zone.reason ? t("zone.pausedBody", { reason: zone.reason }) : t("zone.pausedNoReason")}</p>
          </div>
        ) : zoneDelayText(t, zone) ? (
          <p className="notice" role="status">
            {zoneDelayText(t, zone)}
          </p>
        ) : null}
        {!place.chosen ? (
          <div className="notice between" style={{ flexWrap: "wrap" }}>
            <p>{t("web.notChosen")}</p>
            <Button kind="link" onClick={() => setPicking(true)}>
              {t("web.setArea")}
            </Button>
          </div>
        ) : null}

        {list.isError && !list.data ? (
          <Retry onRetry={() => void list.refetch()} />
        ) : !list.data ? (
          <Spinner />
        ) : zone?.status === "outside" ? (
          <div className="stack center page">
            <h2>{t("zone.outsideTitle")}</h2>
            <p className="muted">{t("web.outsideBody")}</p>
            <Button onClick={() => setPicking(true)}>{t("address.change")}</Button>
          </div>
        ) : (
          <>
            {!filtering && feed.data ? (
              <>
                {feed.data.banners.length ? (
                  <div className="banners">
                    {feed.data.banners.map((b) => (
                      <button key={b.id} type="button" className="banner" onClick={() => tapBanner(b)}>
                        {b.image_url ? <img src={b.image_url} alt="" /> : <Plate cuisines={[b.target_kind === "cuisine" ? b.target : "rolls"]} />}
                        <div>
                          <h2>{b.title}</h2>
                          {b.subtitle ? <p>{b.subtitle}</p> : null}
                        </div>
                      </button>
                    ))}
                  </div>
                ) : null}
                {saved.length ? (
                  <Shelf title={t("fav.row")} onAll={() => router.push("/account/favourites")}>
                    {saved.map((r) => (
                      <RestaurantCard key={r.id} r={r} small />
                    ))}
                  </Shelf>
                ) : null}
                {feed.data.collections.map((c) => (
                  <Shelf key={c.key} title={t(`collection.${c.key}` as MessageKey)} onAll={() => jump({ ...NO_FILTERS, collection: c.key })}>
                    {c.restaurants.map((r) => (
                      <RestaurantCard key={r.id} r={r} small />
                    ))}
                  </Shelf>
                ))}
              </>
            ) : null}

            <section className="stack" ref={listTop} aria-busy={list.isPlaceholderData}>
              <h2>{filters.collection ? t(`collection.${filters.collection}` as MessageKey) : filters.cuisine ? cuisineLabel(t, filters.cuisine) : t("home.allRestaurants")}</h2>
              <div className="filters">
                <select className="chip" aria-label={t("filter.sortBy")} value={filters.sort} onChange={(e) => set({ sort: e.target.value as ListFilters["sort"] })}>
                  {SORTS.map((s) => (
                    <option key={s} value={s}>
                      {t(`sort.${s}` as MessageKey)}
                    </option>
                  ))}
                </select>
                <Chip on={filters.rating4} onClick={() => set({ rating4: !filters.rating4 })}>
                  {t("filter.rating4")}
                </Chip>
                <Chip on={filters.fast} onClick={() => set({ fast: !filters.fast })}>
                  {t("filter.fast")}
                </Chip>
                <Chip on={filters.veg} onClick={() => set({ veg: !filters.veg })}>
                  <VegMark veg /> {t("home.vegOnly")}
                </Chip>
                <Chip on={filters.budget} onClick={() => set({ budget: !filters.budget })}>
                  {t("filter.budget")}
                </Chip>
                <Chip on={dieting || filters.diets.length > 0} onClick={() => setDieting(!dieting)}>
                  {t("diet.title")}
                </Chip>
                {badges && Object.keys(badges.by_restaurant).length ? (
                  <Chip on={filters.offers} onClick={() => set({ offers: !filters.offers })}>
                    {t("offer.filter")}
                  </Chip>
                ) : null}
                {filtering ? (
                  <Button kind="link" className="nowrap" onClick={() => setFilters(NO_FILTERS)}>
                    {t("filter.clear", { count: activeCount(filters) })}
                  </Button>
                ) : null}
              </div>
              {dieting || filters.diets.length ? <DietChips value={filters.diets} onChange={(diets) => set({ diets })} choices={DIETS.slice(1)} /> : null}
              <p className="sr" role="status">
                {t("home.restaurantsNearby", { count: shown.length })}
              </p>
              {shown.length ? (
                <div className="grid">
                  {(filtering ? [] : (feed.data?.ads ?? [])).map((a) => (
                    <AdCard key={`ad-${a.restaurant.id}`} ad={a} eager />
                  ))}
                  {shown.map((r, i) => (
                    <RestaurantCard key={r.id} r={r} eager={i < 4} />
                  ))}
                </div>
              ) : (
                <p className="page">{filtering ? t("filter.none") : t("home.empty")}</p>
              )}
            </section>
          </>
        )}
      </div>
      <CartBar />
    </>
  );
}

function Shelf({ title, onAll, children }: { title: string; onAll: () => void; children: ReactNode }) {
  const { t } = useI18n();
  return (
    <section className="stack">
      <div className="between">
        <h2>{title}</h2>
        <Button kind="link" className="nowrap" onClick={onAll} aria-label={`${t("home.seeAll")}: ${title}`}>
          {t("home.seeAll")}
        </Button>
      </div>
      <div className="rail">{children}</div>
    </section>
  );
}

function Chip({ on, onClick, children }: { on: boolean; onClick: () => void; children: ReactNode }) {
  return (
    <button type="button" className="chip" aria-pressed={on} onClick={onClick}>
      {children}
    </button>
  );
}
