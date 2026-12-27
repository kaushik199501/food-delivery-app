import type { Quote } from "@fd/api-client";
import { formatDistance, formatMoney } from "@fd/i18n";
import { useQuery } from "@tanstack/react-query";
import { randomUUID } from "expo-crypto";
import { router } from "expo-router";
import { useMemo, useState } from "react";
import { Pressable, ScrollView, StyleSheet, View } from "react-native";

import { QtyStepper, VegMark } from "@/components/food";
import { Button, Field, Screen, T } from "@/components/ui";
import type { MessageKey } from "@fd/i18n";
import { useCart } from "@/lib/cart";
import { errorKey } from "@/lib/errors";
import { useI18n } from "@/lib/i18n";
import { checkAddress, labelOf, useDeliveryPlace } from "@/lib/addresses";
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
  const [payment, setPayment] = useState<"cod" | "online">("cod");
  const [placing, setPlacing] = useState(false);
  const [error, setError] = useState<string | null>(null);
  // One key per checkout attempt: a retry after a network blip can't create a second order.
  const idempotencyKey = useMemo(() => randomUUID(), []);

  const lines = cart.items.map((i) => ({ item_id: i.itemId, quantity: i.quantity }));
  const body = {
    restaurant_id: cart.restaurant?.id ?? "",
    lines,
    address: { text: saved?.text ?? place.label ?? "-", lat: place.lat, lng: place.lng },
    tip_paise: tip,
  };

  const quote = useQuery({
    queryKey: ["quote", body.restaurant_id, JSON.stringify(lines), place.lat, place.lng, tip],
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
        body: { ...body, payment_method: payment, delivery_note: note.trim(), idempotency_key: idempotencyKey },
      });
      if (data) {
        cart.clear();
        router.replace({ pathname: "/order/[id]", params: { id: data.id } });
      } else {
        setError(e?.error.code === "not_serviceable" ? t("restaurant.notServiceable") : t(errorKey(e)));
      }
    } catch {
      setError(t("common.offline"));
    } finally {
      setPlacing(false);
    }
  }

  const bill = quote.data?.bill;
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

        <View style={styles.box}>
          {cart.items.map((i) => (
            <View key={i.itemId} style={styles.line}>
              <VegMark veg={i.isVeg} />
              <T style={styles.flex}>{i.name}</T>
              <QtyStepper
                qty={i.quantity}
                onAdd={() => cart.add(cart.restaurant!, { itemId: i.itemId, name: i.name, pricePaise: i.pricePaise, isVeg: i.isVeg })}
                onRemove={() => cart.remove(i.itemId)}
              />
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
          <Choice on={payment === "cod"} label={t("cart.cod")} onPress={() => setPayment("cod")} />
          <Choice on={payment === "online"} label={t("cart.online")} onPress={() => setPayment("online")} />
        </View>

        <View style={styles.box}>
          <T style={{ fontFamily: fontFamily(locale, "semibold") }}>{t("order.bill")}</T>
          {bill ? (
            <>
              <BillRow label={t("cart.itemTotal")} paise={bill.items_total_paise} />
              <BillRow label={t("cart.deliveryFee")} paise={bill.delivery_fee_paise} />
              <BillRow label={t("cart.platformFee")} paise={bill.platform_fee_paise} />
              <BillRow label={t("cart.taxes")} paise={bill.tax_paise} />
              {bill.tip_paise ? <BillRow label={t("cart.tip")} paise={bill.tip_paise} /> : null}
              <View style={styles.divider} />
              <BillRow label={t("cart.toPay")} paise={bill.total_paise} strong />
            </>
          ) : quoteErr ? (
            <T variant="error">
              {quoteErr.body?.error?.code === "not_serviceable" ? t("restaurant.notServiceable") : t(errorKey(quoteErr.body))}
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
      <View style={styles.footer}>
        <Button
          title={bill ? `${t("cart.placeOrder")} · ${formatMoney(locale, bill.total_paise)}` : t("cart.placeOrder")}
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

function BillRow({ label, paise, strong }: { label: string; paise: number; strong?: boolean }) {
  const { locale } = useI18n();
  const f = strong ? { fontFamily: fontFamily(locale, "semibold") } : undefined;
  return (
    <View style={styles.billRow}>
      <T style={f}>{label}</T>
      <T style={f}>{formatMoney(locale, paise)}</T>
    </View>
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
  billRow: { flexDirection: "row", justifyContent: "space-between" },
  divider: { height: 1, backgroundColor: colors.border },
  footer: { paddingVertical: space.sm },
  warn: { color: "#8A5A00" },
});
