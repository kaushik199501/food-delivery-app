"use client";

import type { Ad, RestaurantSummary } from "@fd/api-client";
import { cuisineLabel } from "@fd/customer-core/discovery";
import { badgeFor, offerText } from "@fd/customer-core/offers";
import Link from "next/link";

import { useI18n } from "@/lib/i18n";
import { useOfferBadges } from "@/lib/offers";
import { useSession } from "@/lib/session";
import { restaurantPath } from "@/lib/urls";

import { Heart } from "./Heart";
import { Plate } from "./Plate";
import { VegMark } from "./ui";

export const isOpen = (r: Pick<RestaurantSummary, "is_accepting_orders" | "open_now">) => r.is_accepting_orders && r.open_now;

/** A paid place, always marked "Ad"; the tap is reported so the restaurant is charged. */
export function AdCard({ ad, eager, onOpen }: { ad: Ad; eager?: boolean; onOpen?: () => void }) {
  const { api } = useSession();
  return (
    <RestaurantCard
      r={ad.restaurant}
      eager={eager}
      ad
      onOpen={() => {
        // Never in the way of opening the restaurant.
        api.catalog.POST("/v1/ads/click", { body: { token: ad.token }, keepalive: true }).catch(() => undefined);
        onOpen?.();
      }}
    />
  );
}

export function RestaurantCard({ r, eager, small, ad, onOpen }: { r: RestaurantSummary; eager?: boolean; small?: boolean; ad?: boolean; onOpen?: () => void }) {
  const { t, locale, money, distance } = useI18n();
  const badges = useOfferBadges().data;
  const offer = small ? badges?.by_restaurant[r.id] : badgeFor(badges, r.id);
  return (
    <div className="rcard-box">
      <Link href={restaurantPath(r)} className={isOpen(r) ? "rcard" : "rcard shut"} onClick={onOpen} prefetch={false}>
        <div className="pic">
          {r.image_url ? <img src={r.image_url} alt="" loading={eager ? "eager" : "lazy"} decoding="async" /> : <Plate cuisines={r.cuisines} />}
          {ad ? (
            <span className="ad-mark" title={t("ad.about")}>
              {t("ad.label")}
            </span>
          ) : null}
        </div>
        <div className="between">
          <h3 className="clip">{r.name}</h3>
          <Rating value={r.rating} />
        </div>
        {small ? null : <p className="muted clip">{r.cuisines.map((c) => cuisineLabel(t, c)).join(", ")}</p>}
        <p className="facts muted">
          <span>{t("restaurant.deliveryTime", { minutes: r.eta_minutes })}</span>
          <span>{small ? r.area : distance(r.distance_m)}</span>
          {small ? null : <span>{t("restaurant.costForTwo", { amount: money(r.avg_cost_for_two_paise) })}</span>}
        </p>
        {r.is_pure_veg && !small ? (
          <p>
            <VegMark veg /> {t("home.vegOnly")}
          </p>
        ) : null}
        {offer ? <p className="offer clip">{offerText(t, locale, offer)}</p> : null}
        {r.busy_minutes > 0 && !small ? <p className="offer">{t("delay.busyChip", { minutes: r.busy_minutes })}</p> : null}
        <ClosedNote r={r} />
      </Link>
      <Heart kind="restaurant" id={r.id} name={r.name} />
    </div>
  );
}

export function Rating({ value }: { value: number }) {
  if (value <= 0) return null;
  return <span className="rating">{value.toFixed(1)} ★</span>;
}

export function ClosedNote({ r }: { r: Pick<RestaurantSummary, "is_accepting_orders" | "open_now" | "opens_at"> }) {
  const { t, opensAt } = useI18n();
  if (isOpen(r)) return null;
  return <p className="bad">{!r.open_now && r.opens_at ? `${t("open.closedNow")}. ${opensAt(r.opens_at)}` : t("restaurant.closed")}</p>;
}
