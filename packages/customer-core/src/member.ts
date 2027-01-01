import type { Bill, MemberBenefits } from "@fd/api-client";
import { formatMoney, type Locale, type MessageKey } from "@fd/i18n/format";

type Translate = (key: MessageKey, vars?: Record<string, string | number>) => string;

/** What a plan gives, one line per benefit. */
export function benefitLines(t: Translate, locale: Locale, b: MemberBenefits): string[] {
  const money = (p: number) => formatMoney(locale, p);
  const out: string[] = [];
  if (b.free_delivery) {
    out.push(b.free_delivery_min_paise ? t("member.freeDelivery", { amount: money(b.free_delivery_min_paise) }) : t("member.freeDeliveryAll"));
  }
  if (b.discount_bps) {
    out.push(
      [
        t("member.percent", { percent: b.discount_bps / 100 }),
        ...(b.discount_max_paise ? [t("member.upTo", { amount: money(b.discount_max_paise) })] : []),
        ...(b.discount_min_paise ? [t("member.from", { amount: money(b.discount_min_paise) })] : []),
      ].join(", "),
    );
  }
  return out;
}

/** The part of the discount that came from the coupon, not the membership. */
export const couponSaving = (b: Pick<Bill, "discount_paise" | "member_saving_paise">) => b.discount_paise - b.member_saving_paise;
