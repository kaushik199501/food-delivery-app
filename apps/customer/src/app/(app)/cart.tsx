import type { Quote } from "@fd/api-client";
import { formatDistance, formatMoney } from "@fd/i18n";
import { useQuery } from "@tanstack/react-query";
import { randomUUID } from "expo-crypto";
import { router } from "expo-router";
import { useMemo, useState } from "react";
import { Pressable, ScrollView, StyleSheet, View } from "react-native";

import { BillDetails } from "@/components/BillDetails";
import { QtyStepper, VegMark } from "@/components/food";
import { OffersSheet } from "@/components/OffersSheet";
import { Button, Field, Screen, T } from "@/components/ui";
import type { MessageKey } from "@fd/i18n";
import { cartRules } from "@fd/customer-core/cart";
import { useCart } from "@/lib/cart";
import { errorKey } from "@fd/customer-core/errors";
import { useI18n } from "@/lib/i18n";
import { labelOf } from "@fd/customer-core/addresses";
import { checkAddress, useDeliveryPlace } from "@/lib/addresses";
import { delayTexts } from "@fd/customer-core/delays";
import { problemKey } from "@fd/customer-core/offers";
import { type PayChoice, walletCovers } from "@fd/customer-core/payments";
import { payOnline } from "@/lib/payments";
import { api } from "@/lib/session";
import { colors, fontFamily, radius, space } from "@/lib/theme";

const TIPS = [0, 2000, 3000, 5000];

/** Cart and checkout on one screen: items, address, tip, note, payment, bill, one button. */
export default function CartScreen() {
  const { t, locale } = useI18n();
  const cart = useCart();
  const { place } = useDeliveryPlace();
  const saved = place.kind === "saved" ? place.address : undefined;
  const [note, setNote] = useState("");
  const [tip, setTip] = useState(0);
  const [payment, setPayment] = useState<PayChoice>("online");
  const [coupon, setCoupon] = useState("");
  const [offersOpen, setOffersOpen] = useState(false);
  const [placing, setPlacing] = useState(false);
  const [error, setError] = useState<string | null>(null);
  // One key per checkout attempt: a retry after a network blip can't create a second order.
  const idempotencyKey = useMemo(() => randomUUID(), []);

  const lines = cartRules.toLines(cart);
  const body = {
    restaurant_id: cart.restaurant?.id ?? "",
    lines,
    address: { text: saved?.text ?? place.label ?? "-", lat: place.lat, lng: place.lng },
    tip_paise: tip,
    ...(coupon ? { coupon_code: coupon } : {}),
  };

  const quote = useQuery({
    queryKey: ["quote", body.restaurant_id, JSON.stringify(lines), place.lat, place.lng, tip, coupon],
    queryFn: async (): Promise<Quote> => {
      const { data, error: e } = await api.orders.POST("/v1/orders/quote", { body });
      if (e) throw Object.assign(new Error(e.error.message), { body: e });
      return data;
    },
    enabled: lines.length > 0,
    placeholderData: (prev) => prev, // keep the old bill on screen while quantities change
  });

  // Gentle reminders about the chosen address (never blocks the order).
  const check = useQuery({
    queryKey: ["address-check", saved?.id, saved?.house, saved?.area, saved?.lat, saved?.lng],
    queryFn: () =>
      checkAddress({ label: saved!.label, label_note: saved!.label_note, house: saved!.house, area: saved!.area, landmark: saved!.landmark, lat: saved!.lat, lng: saved!.lng }),
    enabled: !!saved,
    staleTime: Infinity,
  });

  if (!cart.restaurant || cart.items.length === 0) {
    return (
      <Screen>
        <View style={styles.center}>
          <T variant="title">{t("cart.empty")}</T>
          <Button kind="link" title={t("order.backHome")} onPress={() => router.replace("/")} />
        </View>
      </Screen>
    );
  }

  async function placeOrder() {
    if (!saved) {
      setError(t("cart.addressNeeded"));
      return;
    }
    setPlacing(true);
    setError(null);
    try {
      const { data, error: e } = await api.orders.POST("/v1/orders", {
        body: { ...body, payment_method: method, delivery_note: note.trim(), idempotency_key: idempotencyKey },
      });
      if (data) {
        cart.clear();
        setCoupon("");
        // Online: go straight to the payment page; whatever happens there, the
        // order screen picks up from the server's answer (pay again, pay cash, cancel).
        if (data.status === "awaiting_payment") await payOnline(data.id).catch(() => undefined);
        router.replace({ pathname: "/order/[id]", params: { id: data.id } });
      } else {
        setError(t(errorKey(e)));
        if (e?.error.code === "coupon_invalid") void quote.refetch(); // show why on the bill
      }
    } catch {
      setError(t("common.offline"));
    } finally {
      setPlacing(false);
    }
  }

  const bill = quote.data?.bill;
  const applied = quote.data?.coupon?.applied ? quote.data.coupon : undefined;
  const problem = quote.data?.coupon && !quote.data.coupon.applied ? quote.data.coupon : undefined;
  const best = quote.data?.offers.find((o) => o.usable);
  const offerCount = quote.data?.offers.length ?? 0;
  const canWallet = walletCovers(quote.data?.wallet_balance_paise, bill?.total_paise);
  const method: PayChoice = payment === "wallet" && !canWallet ? "online" : payment;
  const quoteErr = quote.error as (Error & { body?: { error?: { code?: string } } }) | null;

  return (
    <Screen>
      <ScrollView contentContainerStyle={styles.body} keyboardShouldPersistTaps="handled">
        <Button kind="link" title={`‹ ${t("common.back")}`} onPress={() => router.back()} />
        <T variant="title" accessibilityRole="header">
          {cart.restaurant.name}
        </T>
        {quote.data ? (
          <T variant="muted">
            {t("cart.eta", { minutes: quote.data.eta_minutes })} · {t("cart.distance", { distance: formatDistance(locale, quote.data.bill.distance_m) })}
          </T>
        ) : null}
        {delayTexts(t, quote.data?.delays).map((d) => (
          <T key={d} style={styles.warn}>
            ⏱ {d}
          </T>
        ))}

        <View style={styles.box}>
          {cart.items.map((i) => (
            <View key={i.key} style={styles.line}>
              <VegMark veg={i.isVeg} />
              <View style={styles.flex}>
                <T>{i.name}</T>
                {i.options ? <T variant="muted">{i.options}</T> : null}
              </View>
              <QtyStepper qty={i.quantity} onAdd={() => cart.increment(i.key)} onRemove={() => cart.remove(i.key)} />
              <T style={styles.amount}>{formatMoney(locale, i.pricePaise * i.quantity)}</T>
            </View>
          ))}
        </View>

        <View style={styles.box}>
          <T style={{ fontFamily: fontFamily(locale, "semibold") }}>{t("cart.address")}</T>
          {saved ? (
            <>
              <T>{labelOf(t, saved)}</T>
              <T variant="muted">{saved.text}</T>
              {check.data?.warnings.map((w) => (
                <T key={w.code} style={styles.warn}>
                  {t(`address.warn.${w.code}` as MessageKey, { place: check.data?.place?.area ?? "" })}
                </T>
              ))}
              <View style={styles.row}>
                <Button kind="link" title={t("address.change")} onPress={() => router.push({ pathname: "/addresses", params: { pick: "1" } })} />
                <Button kind="link" title={t("address.edit")} onPress={() => router.push({ pathname: "/addresses/edit", params: { id: saved.id } })} />
              </View>
            </>
          ) : (
            <>
              <T variant="muted">{t("cart.addressNeeded")}</T>
              <Button title={t("address.add")} onPress={() => router.push({ pathname: "/addresses/edit", params: { pick: "1" } })} />
            </>
          )}
        </View>
        <Field label={t("cart.note")} placeholder={t("cart.notePlaceholder")} value={note} onChangeText={setNote} maxLength={200} />

        <T style={{ fontFamily: fontFamily(locale, "semibold") }}>{t("cart.tip")}</T>
        <View style={styles.row}>
          {TIPS.map((v) => (
            <Choice key={v} on={tip === v} label={v === 0 ? t("cart.noTip") : formatMoney(locale, v)} onPress={() => setTip(v)} />
          ))}
        </View>

        <T style={{ fontFamily: fontFamily(locale, "semibold") }}>{t("cart.payment")}</T>
        <View style={styles.row}>
          <Choice on={payment === "online"} label={t("cart.online")} onPress={() => setPayment("online")} />
          <Choice on={payment === "cod"} label={t("cart.cod")} onPress={() => setPayment("cod")} />
          {canWallet ? (
            <Choice
              on={payment === "wallet"}
              label={t("cart.wallet", { amount: formatMoney(locale, quote.data?.wallet_balance_paise ?? 0) })}
              onPress={() => setPayment("wallet")}
            />
          ) : null}
        </View>

        <View style={styles.box}>
          <T style={{ fontFamily: fontFamily(locale, "semibold") }}>{t("offer.title")}</T>
          {applied ? (
            <View style={styles.line}>
              <View style={styles.flex}>
                <T style={styles.good}>✓ {t("offer.applied", { code: applied.code })}</T>
                {bill?.discount_paise ? <T variant="muted">{t("offer.youSave", { amount: formatMoney(locale, bill.discount_paise) })}</T> : null}
              </View>
              <Button kind="link" title={t("offer.remove")} onPress={() => setCoupon("")} />
            </View>
          ) : best ? (
            <View style={styles.line}>
              <T style={styles.flex}>{t("offer.best", { amount: formatMoney(locale, best.savings_paise), code: best.code })}</T>
              <Button kind="link" title={t("offer.apply")} onPress={() => setCoupon(best.code)} />
            </View>
          ) : null}
          {problem ? (
            <View style={styles.line}>
              <T style={[styles.flex, styles.warn]} accessibilityLiveRegion="polite">
                {problem.code}: {t(problemKey(problem.problem), { amount: formatMoney(locale, problem.gap_paise ?? 0) })}
              </T>
              <Button kind="link" title={t("offer.remove")} onPress={() => setCoupon("")} />
            </View>
          ) : null}
          <Button
            kind="link"
            title={offerCount ? `${t("offer.seeAll")} (${offerCount})` : t("offer.haveCode")}
            onPress={() => setOffersOpen(true)}
          />
        </View>

        <View style={styles.box}>
          <T style={{ fontFamily: fontFamily(locale, "semibold") }}>{t("order.bill")}</T>
          {bill ? (
            <BillDetails bill={bill} hints />
          ) : quoteErr ? (
            <T variant="error">
              {t(errorKey(quoteErr.body))}
            </T>
          ) : (
            <T variant="muted">…</T>
          )}
        </View>
        {error ? (
          <T variant="error" accessibilityLiveRegion="polite">
            {error}
          </T>
        ) : null}
      </ScrollView>
      <OffersSheet visible={offersOpen} offers={quote.data?.offers ?? []} onApply={setCoupon} onClose={() => setOffersOpen(false)} />
      <View style={styles.footer}>
        <Button
          title={
            !bill
              ? t("cart.placeOrder")
              : method === "online"
                ? t("cart.payAndOrder", { amount: formatMoney(locale, bill.total_paise) })
                : `${t("cart.placeOrder")} · ${formatMoney(locale, bill.total_paise)}`
          }
          onPress={placeOrder}
          loading={placing}
          disabled={!bill}
        />
      </View>
    </Screen>
  );
}

function Choice({ on, label, onPress }: { on: boolean; label: string; onPress: () => void }) {
  return (
    <Pressable
      accessibilityRole="radio"
      accessibilityState={{ selected: on }}
      onPress={onPress}
      style={[styles.choice, on && styles.choiceOn]}
    >
      <T style={on ? styles.choiceTextOn : undefined}>{label}</T>
    </Pressable>
  );
}

const styles = StyleSheet.create({
  flex: { flex: 1 },
  center: { flex: 1, alignItems: "center", justifyContent: "center", gap: space.sm },
  body: { gap: space.md, paddingBottom: space.lg },
  box: { borderWidth: 1, borderColor: colors.border, borderRadius: radius.md, padding: space.md, gap: space.sm },
  line: { flexDirection: "row", alignItems: "center", gap: space.sm },
  amount: { minWidth: 64, textAlign: "right" },
  row: { flexDirection: "row", flexWrap: "wrap", gap: space.sm },
  choice: {
    minHeight: 44,
    paddingHorizontal: space.md,
    justifyContent: "center",
    borderRadius: radius.lg,
    borderWidth: 1.5,
    borderColor: colors.border,
  },
  choiceOn: { borderColor: colors.brand, backgroundColor: "#FDECEE" },
  choiceTextOn: { color: colors.brandDark },
  good: { color: colors.success },
  footer: { paddingVertical: space.sm },
  warn: { color: "#8A5A00" },
});
