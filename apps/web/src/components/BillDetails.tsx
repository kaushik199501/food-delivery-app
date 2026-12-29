"use client";

import type { Bill } from "@fd/api-client";
import { couponSaving } from "@fd/customer-core/member";
import { feesTax, surgeKey } from "@fd/customer-core/offers";

import { useI18n } from "@/lib/i18n";

/** Every line of a bill. Fees that are 0 are left out; each extra fee says why it is there. */
export function BillDetails({ bill, hints, pickup }: { bill: Bill; hints?: boolean; pickup?: boolean }) {
  const { t, money } = useI18n();
  return (
    <div className="bill">
      <Row label={t("cart.itemTotal")} value={money(bill.items_total_paise)} />
      {pickup ? null : <Row label={t("cart.deliveryFee")} value={money(bill.delivery_fee_paise)} />}
      {bill.surge_fee_paise ? <Row label={t(surgeKey(bill.surge_reason))} value={money(bill.surge_fee_paise)} hint={hints ? t("cart.surgeHint") : undefined} /> : null}
      <Row label={t("cart.platformFee")} value={money(bill.platform_fee_paise)} />
      {bill.small_cart_fee_paise ? (
        <Row
          label={t("cart.smallCartFee")}
          value={money(bill.small_cart_fee_paise)}
          hint={hints && bill.small_cart_gap_paise ? t("cart.smallCartHint", { amount: money(bill.small_cart_gap_paise) }) : undefined}
        />
      ) : null}
      <Row label={t("cart.taxes")} value={money(bill.tax_paise)} hint={t("web.taxDetail", { food: money(bill.food_tax_paise), fees: money(feesTax(bill)) })} />
      {bill.tip_paise ? <Row label={t("cart.tip")} value={money(bill.tip_paise)} /> : null}
      {bill.member_saving_paise ? <Row label={t("member.billLine")} value={`−${money(bill.member_saving_paise)}`} good /> : null}
      {couponSaving(bill) ? <Row label={t("cart.discount", { code: bill.coupon_code ?? "" })} value={`−${money(couponSaving(bill))}`} good /> : null}
      <div className="between total">
        <span>{t("cart.toPay")}</span>
        <span>{money(bill.total_paise)}</span>
      </div>
    </div>
  );
}

function Row({ label, value, hint, good }: { label: string; value: string; hint?: string; good?: boolean }) {
  return (
    <div className={good ? "good strong" : undefined}>
      <div className="between">
        <span>{label}</span>
        <span className="nowrap">{value}</span>
      </div>
      {hint ? <small className="muted">{hint}</small> : null}
    </div>
  );
}
