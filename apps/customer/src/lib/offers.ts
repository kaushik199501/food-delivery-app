import type { Bill, CouponProblem, OfferBadge, OfferBadges, SurgeReason } from "@fd/api-client";
import { formatMoney, type Locale, type MessageKey } from "@fd/i18n";
import { useQuery } from "@tanstack/react-query";

import { api } from "./session";

type Translate = (key: MessageKey, vars?: Record<string, string | number>) => string;
type OfferShape = Pick<OfferBadge, "kind" | "value" | "max_discount_paise">;

/** "20% off up to ₹120", "₹100 off" or "Free delivery". */
export function offerText(t: Translate, locale: Locale, o: OfferShape): string {
  switch (o.kind) {
    case "percent": {
      const percent = Math.round(o.value / 100);
      return o.max_discount_paise > 0
        ? t("offer.percentUpTo", { percent, max: formatMoney(locale, o.max_discount_paise) })
        : t("offer.percent", { percent });
    }
    case "flat":
      return t("offer.flat", { amount: formatMoney(locale, o.value) });
    default:
      return t("offer.freeDelivery");
  }
}

/** The translated reason a coupon doesn't apply. */
export function problemKey(p: CouponProblem | undefined): MessageKey {
  return `offer.problem.${p ?? "not_found"}` as MessageKey;
}

/** The bill row label for a surge fee. */
export function surgeKey(r: SurgeReason | undefined): MessageKey {
  return `cart.surge.${r ?? "demand"}` as MessageKey;
}

/** The fees part of the GST, for "GST on food ₹x · on fees ₹y". */
export function feesTax(b: Pick<Bill, "tax_paise" | "food_tax_paise">): number {
  return b.tax_paise - b.food_tax_paise;
}

/** The restaurant's own best offer, else one that works everywhere. */
export function badgeFor(b: OfferBadges | undefined, restaurantId: string): OfferBadge | undefined {
  return b?.by_restaurant[restaurantId] ?? b?.everywhere[0];
}

/** Restaurants that have an offer of their own (for the "Offers" chip). */
export function hasOwnOffer(b: OfferBadges | undefined, restaurantId: string): boolean {
  return !!b?.by_restaurant[restaurantId];
}

/** Live offers for restaurant cards; refreshed at most once a minute. */
export function useOfferBadges() {
  return useQuery({
    queryKey: ["offer-badges"],
    queryFn: async (): Promise<OfferBadges> => {
      const { data, error } = await api.orders.GET("/v1/offers");
      if (error) throw new Error("offers");
      return data;
    },
    staleTime: 60_000,
    retry: 1,
  });
}
