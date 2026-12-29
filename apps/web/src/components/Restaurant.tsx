"use client";

import type { DietFilter, MenuItem, OfferBadges, RestaurantPage } from "@fd/api-client";
import { cartRules } from "@fd/customer-core/cart";
import { needsSheet } from "@fd/customer-core/customise";
import { fitsAll, usefulDiets } from "@fd/customer-core/diet";
import { cuisineLabel } from "@fd/customer-core/discovery";
import { offerText } from "@fd/customer-core/offers";
import { useQuery } from "@tanstack/react-query";
import Link from "next/link";
import { useEffect, useMemo, useState } from "react";

import { useCartView } from "@/lib/cart";
import { useI18n } from "@/lib/i18n";
import { useOfferBadges } from "@/lib/offers";
import { useSession } from "@/lib/session";
import { useCartActions } from "@/lib/useCartActions";

import { CartBar } from "./CartBar";
import { CartLines } from "./CartLines";
import { DietChips } from "./DietChips";
import { GroupNotice } from "./GroupView";
import { Heart } from "./Heart";
import { PartyLink } from "./PartyAsk";
import { Plate } from "./Plate";
import { Rating } from "./RestaurantCard";
import { StartGroup } from "./StartGroup";
import { DishMarks, Field, QtyStepper, VegMark } from "./ui";

/** One restaurant: its facts, then the menu with the cart alongside. */
export function Restaurant({ initial, offers, dish }: { initial: RestaurantPage; offers: OfferBadges | null; dish?: string }) {
  const { t, locale, money, opensAt } = useI18n();
  const { api, ready } = useSession();
  const id = initial.restaurant.id;
  const page = useQuery({
    queryKey: ["restaurant", id],
    initialData: initial,
    staleTime: 60_000,
    queryFn: async () => {
      const { data } = await api.catalog.GET("/v1/restaurants/{id}", { params: { path: { id } } });
      if (!data) throw new Error("restaurant");
      return data;
    },
  }).data;
  const { restaurant: r, open, hours } = page;
  const cart = useCartView();
  const { add, remove, dialogs } = useCartActions({ id, name: r.name });
  const badges = useOfferBadges(offers).data;
  const own = badges?.by_restaurant[id];
  const deals = [...(own ? [own] : []), ...(badges?.everywhere ?? [])].slice(0, 4);
  const [find, setFind] = useState("");
  const [diets, setDiets] = useState<DietFilter[]>([]);
  const choices = useMemo(() => usefulDiets(page.menu.flatMap((c) => c.items)), [page.menu]);

  const menu = useMemo(() => {
    const words = find.trim().toLocaleLowerCase();
    return page.menu
      .map((c) => ({ ...c, items: c.items.filter((i) => fitsAll(i, diets) && (!words || `${i.name} ${i.description}`.toLocaleLowerCase().includes(words))) }))
      .filter((c) => c.items.length);
  }, [page.menu, find, diets]);
  const active = useActiveSection(menu.map((c) => c.id));

  // Opened from search: bring that dish into view.
  useEffect(() => {
    if (dish) document.getElementById(`dish-${dish}`)?.scrollIntoView({ block: "center" });
  }, [dish]);

  // Outside opening hours people can still order for a later time.
  const closed = !r.is_accepting_orders;
  const inThisCart = cart.restaurant?.id === id;

  // Counted once a day per person for the owner's insights (#47), so wait to know who is signed in.
  const step = !ready ? null : inThisCart && cart.items.length ? "cart" : "menu";
  useEffect(() => {
    if (step) api.catalog.POST("/v1/restaurants/{id}/visits", { params: { path: { id } }, body: { step }, keepalive: true }).catch(() => undefined);
  }, [api, id, step]);

  return (
    <>
      <div className="rhead">
        <div className="wrap rhead-in">
          <div className="stack" style={{ gap: 8 }}>
            <div className="row" style={{ flexWrap: "nowrap" }}>
              <h1>{r.name}</h1>
              <Heart kind="restaurant" id={r.id} name={r.name} />
            </div>
            <p>
              {r.cuisines.map((c) => cuisineLabel(t, c)).join(", ")}
              <br />
              <span className="muted">{r.address || r.area}</span>
            </p>
            <p className="facts">
              {r.rating > 0 ? (
                <Link href={`/restaurant/${id}/reviews`}>
                  <Rating value={r.rating} /> {t("reviews.count", { count: r.rating_count })}
                </Link>
              ) : null}
              <span>{t("restaurant.costForTwo", { amount: money(r.avg_cost_for_two_paise) })}</span>
              {r.is_pure_veg ? (
                <span>
                  <VegMark veg /> {t("home.vegOnly")}
                </span>
              ) : null}
            </p>
            {deals.length ? (
              <ul className="facts" style={{ rowGap: 4 }}>
                {deals.map((b) => (
                  <li key={b.code}>
                    <span className="offer">{offerText(t, locale, b)}</span>{" "}
                    <span className="small">
                      {b.code}
                      {b.min_order_paise ? `, ${t("offer.minOrder", { amount: money(b.min_order_paise) })}` : ""}
                    </span>
                  </li>
                ))}
              </ul>
            ) : null}
            {hours.length ? (
              <details>
                <summary>{t("web.hours")}</summary>
                <Hours hours={hours} />
              </details>
            ) : null}
          </div>
          {r.image_url ? <img src={r.image_url} alt="" /> : <Plate cuisines={r.cuisines} />}
        </div>
      </div>

      <div className="wrap">
        {!closed && !open.open_now ? (
          <div className="notice" role="status" style={{ marginTop: 20 }}>
            <strong>
              {t("open.closedNow")}
              {open.opens_at ? `. ${opensAt(open.opens_at)}` : ""}
            </strong>
            <p>{t("when.canPlan")}</p>
          </div>
        ) : closed ? (
          <p className="notice bad-box" role="status" style={{ marginTop: 20 }}>
            {t("restaurant.closed")}
          </p>
        ) : r.busy_minutes > 0 ? (
          <p className="notice" role="status" style={{ marginTop: 20 }}>
            {t("delay.busy", { minutes: r.busy_minutes })}
          </p>
        ) : null}
        <GroupNotice restaurantId={id} />
        <PartyLink restaurantId={id} />
        <div className="menu-layout">
          <nav className="menu-nav" aria-label={t("web.menu")}>
            {menu.map((c) => (
              <a key={c.id} href={`#c-${c.id}`} aria-current={active === c.id}>
                {c.name}
              </a>
            ))}
          </nav>
          <div className="stack-lg">
            <div className="row" style={{ alignItems: "end" }}>
              <div className="grow">
                <Field type="search" label={t("web.searchMenu")} value={find} maxLength={60} onChange={(e) => setFind(e.target.value)} />
              </div>
            </div>
            {choices.length ? <DietChips value={diets} onChange={setDiets} choices={choices} /> : null}
            {menu.length ? null : <p role="status">{t("web.menuEmpty")}</p>}
            {menu.map((c) => (
              <section key={c.id} id={`c-${c.id}`}>
                <h2>{c.name}</h2>
                {c.serves && !c.served_now ? <p className="muted">{t("dish.servedBetween", { from: c.serves.from, until: c.serves.until })}</p> : null}
                {c.items.map((i) => (
                  <Dish
                    key={i.id}
                    item={i}
                    found={i.id === dish}
                    qty={inThisCart ? cartRules.quantityOf(cart, i.id) : 0}
                    closed={closed}
                    later={!open.open_now}
                    onAdd={() => add(i)}
                    onRemove={() => remove(i)}
                  />
                ))}
              </section>
            ))}
          </div>
          <aside className="side-cart" aria-label={t("cart.title")}>
            {cart.items.length ? (
              <div className="stack">
                <div>
                  <h2>{t("cart.title")}</h2>
                  {inThisCart ? null : <p className="muted">{cart.restaurant?.name}</p>}
                </div>
                <CartLines />
                <div className="between strong">
                  <span>{t("cart.itemTotal")}</span>
                  <span>{money(cartRules.subtotalPaise(cart))}</span>
                </div>
                <Link className="btn wide" href={cart.group ? `/g/${cart.group}` : "/cart"}>
                  {t(cart.group ? "group.title" : "web.checkout")}
                </Link>
                {cart.group || !inThisCart ? null : <StartGroup restaurantId={id} />}
              </div>
            ) : (
              <div className="stack">
                <h2>{t("cart.empty")}</h2>
                <p className="muted">{t("web.cartHint")}</p>
                {cart.group ? <Link href={`/g/${cart.group}`}>{t("group.see")}</Link> : <StartGroup restaurantId={id} />}
              </div>
            )}
          </aside>
        </div>
      </div>
      <CartBar menuOnly />
      {dialogs}
    </>
  );
}

function Dish({
  item,
  found,
  qty,
  closed,
  later,
  onAdd,
  onRemove,
}: {
  item: MenuItem;
  found: boolean;
  qty: number;
  closed: boolean;
  later: boolean;
  onAdd: () => void;
  onRemove: () => void;
}) {
  const { t, money } = useI18n();
  return (
    <article className={found ? "dish found" : "dish"} id={`dish-${item.id}`}>
      <div>
        <div className="row" style={{ gap: 4, flexWrap: "nowrap" }}>
          <h3>
            <VegMark veg={item.is_veg} /> {item.name}
          </h3>
          <Heart kind="dish" id={item.id} name={item.name} size={20} />
        </div>
        <p className="strong">
          {item.variants.length ? `${t("dish.from")} ` : ""}
          {money(item.price_paise)}
        </p>
        {item.description ? <p className="muted">{item.description}</p> : null}
        <DishMarks item={item} />
        {!item.served_now && item.serves ? <p className="muted small">{t("dish.servedBetween", { from: item.serves.from, until: item.serves.until })}</p> : null}
      </div>
      <div className="dish-side">
        {item.image_url ? <img src={item.image_url} alt="" loading="lazy" decoding="async" /> : null}
        <QtyStepper qty={qty} name={item.name} onAdd={onAdd} onRemove={onRemove} disabled={closed || !item.is_available || (!item.served_now && !later)} />
        {needsSheet(item) ? <span className="muted small">{t("pick.customisable")}</span> : null}
      </div>
    </article>
  );
}

function Hours({ hours }: { hours: RestaurantPage["hours"] }) {
  const { t, locale } = useI18n();
  // 4 January 1970 was a Sunday, day 0.
  const day = (d: number) => new Intl.DateTimeFormat(`${locale}-IN`, { weekday: "long", timeZone: "UTC" }).format(new Date(Date.UTC(1970, 0, 4 + d)));
  return (
    <dl className="small" style={{ display: "grid", gridTemplateColumns: "max-content auto", gap: "2px 18px", paddingTop: 6 }}>
      {[1, 2, 3, 4, 5, 6, 0].map((d) => (
        <div key={d} style={{ display: "contents" }}>
          <dt>{day(d)}</dt>
          <dd>
            {hours
              .filter((h) => h.day === d)
              .map((h) => `${h.opens}–${h.closes}`)
              .join(", ") || t("web.closedDay")}
          </dd>
        </div>
      ))}
    </dl>
  );
}

/** Which menu section is under the header, for the category list. */
function useActiveSection(ids: string[]): string | undefined {
  const [active, setActive] = useState<string>();
  const key = ids.join();
  useEffect(() => {
    const seen = new IntersectionObserver(
      (entries) => {
        for (const e of entries) if (e.isIntersecting) setActive(e.target.id.slice(2));
      },
      { rootMargin: "-25% 0px -65% 0px" },
    );
    for (const id of key.split(",")) {
      const el = document.getElementById(`c-${id}`);
      if (el) seen.observe(el);
    }
    return () => seen.disconnect();
  }, [key]);
  return active && ids.includes(active) ? active : ids[0];
}
