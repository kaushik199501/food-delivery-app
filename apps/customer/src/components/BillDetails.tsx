import type { Bill } from "@fd/api-client";
import { formatMoney } from "@fd/i18n";
import { StyleSheet, View } from "react-native";

import { T } from "@/components/ui";
import { useI18n } from "@/lib/i18n";
import { couponSaving } from "@fd/customer-core/member";
import { feesTax, surgeKey } from "@fd/customer-core/offers";
import { colors, fontFamily, radius, space } from "@/lib/theme";

/**
 * Every line of a bill, the same in the cart and on a placed order. Fees that
 * are 0 are left out; each extra fee says why it is there.
 */
export function BillDetails({ bill, hints = false, pickup = false }: { bill: Bill; hints?: boolean; pickup?: boolean }) {
  const { t, locale } = useI18n();
  const money = (p: number) => formatMoney(locale, p);
  return (
    <View style={styles.wrap}>
      <Row label={t("cart.itemTotal")} value={money(bill.items_total_paise)} />
      {pickup ? null : <Row label={t("cart.deliveryFee")} value={money(bill.delivery_fee_paise)} />}
      {bill.surge_fee_paise ? (
        <Row label={t(surgeKey(bill.surge_reason))} value={money(bill.surge_fee_paise)} hint={hints ? t("cart.surgeHint") : undefined} />
      ) : null}
      <Row label={t("cart.platformFee")} value={money(bill.platform_fee_paise)} />
      {bill.small_cart_fee_paise ? (
        <Row
          label={t("cart.smallCartFee")}
          value={money(bill.small_cart_fee_paise)}
          hint={hints && bill.small_cart_gap_paise ? t("cart.smallCartHint", { amount: money(bill.small_cart_gap_paise) }) : undefined}
        />
      ) : null}
      <Row
        label={t("cart.taxes")}
        value={money(bill.tax_paise)}
        hint={t("cart.taxDetail", { food: money(bill.food_tax_paise), fees: money(feesTax(bill)) })}
      />
      {bill.tip_paise ? <Row label={t("cart.tip")} value={money(bill.tip_paise)} /> : null}
      {bill.member_saving_paise ? <Row label={t("member.billLine")} value={`−${money(bill.member_saving_paise)}`} good /> : null}
      {couponSaving(bill) ? <Row label={t("cart.discount", { code: bill.coupon_code ?? "" })} value={`−${money(couponSaving(bill))}`} good /> : null}
      <View style={styles.divider} />
      <Row label={t("cart.toPay")} value={money(bill.total_paise)} strong />
      {bill.discount_paise ? (
        <View style={styles.saved} accessibilityLiveRegion="polite">
          <T style={styles.savedText}>{t("cart.saved", { amount: money(bill.discount_paise) })}</T>
        </View>
      ) : null}
    </View>
  );
}

function Row({ label, value, hint, strong, good }: { label: string; value: string; hint?: string; strong?: boolean; good?: boolean }) {
  const { locale } = useI18n();
  const f = [strong ? { fontFamily: fontFamily(locale, "semibold") } : null, good ? styles.good : null];
  return (
    <View>
      <View style={styles.row}>
        <T style={[styles.label, ...f]}>{label}</T>
        <T style={f}>{value}</T>
      </View>
      {hint ? <T variant="muted">{hint}</T> : null}
    </View>
  );
}

const styles = StyleSheet.create({
  wrap: { gap: space.xs },
  row: { flexDirection: "row", justifyContent: "space-between", gap: space.sm },
  label: { flex: 1 },
  divider: { height: 1, backgroundColor: colors.border, marginVertical: space.xs },
  good: { color: colors.success },
  saved: { backgroundColor: "#E8F5EC", borderRadius: radius.md, padding: space.sm, marginTop: space.xs },
  savedText: { color: colors.success, textAlign: "center" },
});
