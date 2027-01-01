import type { Fulfilment, Group, Quote } from "@fd/api-client";
import { formatDistance, formatMoney } from "@fd/i18n";
import { useQuery } from "@tanstack/react-query";
import { randomUUID } from "expo-crypto";
import { Redirect, router, useLocalSearchParams } from "expo-router";
import { useMemo, useState } from "react";
import { ActivityIndicator, Linking, ScrollView, StyleSheet, View } from "react-native";

import { BillDetails } from "@/components/BillDetails";
import { Check, Choice } from "@/components/Choice";
import { QtyStepper, VegMark } from "@/components/food";
import { Split, StartGroup } from "@/components/Group";
import { GiftFields } from "@/components/GiftFields";
import { OffersSheet } from "@/components/OffersSheet";
import { SlotSheet } from "@/components/SlotSheet";
import { Button, Field, Screen, T } from "@/components/ui";
import type { MessageKey } from "@fd/i18n";
import { cartRules } from "@fd/customer-core/cart";
import { useCart } from "@/lib/cart";
import { errorKey } from "@fd/customer-core/errors";
import { useGroup } from "@/lib/group";
import { useI18n } from "@/lib/i18n";
import { labelOf } from "@fd/customer-core/addresses";
import { checkAddress, useDeliveryPlace } from "@/lib/addresses";
import { delayTexts } from "@fd/customer-core/delays";
import { couponSaving } from "@fd/customer-core/member";
import { problemKey } from "@fd/customer-core/offers";
import { directionsUrl, EMPTY_GIFT, type GiftForm, giftProblems, slotText, toReceiver } from "@fd/customer-core/orderKinds";
import { type PayChoice, walletCovers } from "@fd/customer-core/payments";
import { distanceM } from "@fd/customer-core/tracking";
import { payOnline } from "@/lib/payments";
import { api } from "@/lib/session";
import { colors, fontFamily, radius, space } from "@/lib/theme";

const TIPS = [0, 2000, 3000, 5000];

/** Cart and checkout on one screen: items, delivery or pickup, time, address, tip, note, payment, bill, one button. */
export default function CartScreen() {
  const { group: code } = useLocalSearchParams<{ group?: string }>();
  const mine = useCart((s) => s.group);
  const [group, setGroup] = useState<Group | null>(null);
  const g = useGroup(code).data;
  if (!group && g?.is_host && g.status === "locked") setGroup(g); // kept, so ordering doesn't pull the screen away
  if (code && !group) {
    return (
      <Screen>
        <ActivityIndicator style={styles.loader} color={colors.brand} />
      </Screen>
    );
  }
  if (!code && mine) return <Redirect href={{ pathname: "/group/[code]", params: { code: mine } }} />;
  return <Checkout group={group ?? undefined} />;
}

function Checkout({ group }: { group?: Group }) {
  const { t, locale } = useI18n();
  const cart = useCart();
  const restaurant = group ? { id: group.restaurant_id, name: group.restaurant_name } : cart.restaurant;
  const { place } = useDeliveryPlace();
  const saved = place.kind === "saved" ? place.address : undefined;
  const [note, setNote] = useState("");
  const [tip, setTip] = useState(0);
  const [payment, setPayment] = useState<PayChoice>("online");
  const [coupon, setCoupon] = useState("");
  const [offersOpen, setOffersOpen] = useState(false);
  const [fulfilment, setFulfilment] = useState<Fulfilment>("delivery");
  const [slot, setSlot] = useState<string | null>(null); // null = as soon as possible
  const [timeOpen, setTimeOpen] = useState(false);
  const [gift, setGift] = useState<GiftForm | null>(null);
  const [checkGift, setCheckGift] = useState(false);
  const [placing, setPlacing] = useState(false);
  const [error, setError] = useState<string | null>(null);
  // One key per checkout attempt: a retry after a network blip can't create a second order.
  const idempotencyKey = useMemo(() => randomUUID(), []);

  const changeGift = (g: GiftForm | null) => {
    setGift(g);
    setError(null);
  };
  const pickup = fulfilment === "pickup";
  const to = pickup ? null : gift; // orders for someone else are delivered
  const lines = cartRules.toLines(cart);
  const body = {
    restaurant_id: restaurant?.id ?? "",
    lines,
    address: { text: saved?.text ?? place.label ?? "-", lat: place.lat, lng: place.lng },
    ...(group ? { group_code: group.code } : {}),
    fulfilment,
    ...(slot ? { scheduled_for: slot } : {}),
    tip_paise: pickup ? 0 : tip,
    ...(coupon ? { coupon_code: coupon } : {}),
  };

  const quote = useQuery({
    queryKey: ["quote", body.restaurant_id, JSON.stringify(lines), place.lat, place.lng, tip, coupon, fulfilment, slot, group?.code],
    queryFn: async (): Promise<Quote> => {
      const { data, error: e } = await api.orders.POST("/v1/orders/quote", { body });
      if (e) throw Object.assign(new Error(e.error.message), { body: e });
      return data;
    },
    enabled: lines.length > 0 || !!group,
    placeholderData: (prev) => prev, // keep the old bill on screen while quantities change
  });

  // Gentle reminders about the chosen address (never blocks the order).
  const check = useQuery({
    queryKey: ["address-check", saved?.id, saved?.house, saved?.area, saved?.lat, saved?.lng],
    queryFn: () =>
      checkAddress({
        label: saved!.label,
        label_note: saved!.label_note,
        house: saved!.house,
        area: saved!.area,
        landmark: saved!.landmark,
        lat: saved!.lat,
        lng: saved!.lng,
      }),
    enabled: !!saved,
    staleTime: Infinity,
  });

  // Where to collect: only asked for when someone picks pickup.
  const counter = useQuery({
    queryKey: ["restaurant", restaurant?.id],
    enabled: pickup && !!restaurant,
    staleTime: 60_000,
    queryFn: async () => {
      const { data, error: e } = await api.catalog.GET("/v1/restaurants/{id}", { params: { path: { id: restaurant!.id } } });
      if (e) throw new Error(e.error.message);
      return data;
    },
  }).data?.restaurant;

  if (!restaurant || (cart.items.length === 0 && !group)) {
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
    if (!saved && !pickup) {
      setError(t("cart.addressNeeded"));
      return;
    }
    const wrong = to ? Object.values(giftProblems(to))[0] : undefined;
    if (wrong) {
      setCheckGift(true);
      setError(t(wrong));
      return;
    }
    setPlacing(true);
    setError(null);
    try {
      const { data, error: e } = await api.orders.POST("/v1/orders", {
        body: { ...body, payment_method: method, delivery_note: note.trim(), idempotency_key: idempotencyKey, ...(to ? { receiver: toReceiver(to) } : {}) },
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
        if (e?.error.code === "coupon_invalid" || e?.error.code === "membership_ended") void quote.refetch(); // show why on the bill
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
  const prepay = pickup || !!to?.hideBill;
  const method: PayChoice = (payment === "wallet" && !canWallet) || (payment === "cod" && prepay) ? "online" : payment;
  const quoteErr = quote.error as (Error & { body?: { error?: { code?: string } } }) | null;

  const quoteCode = quoteErr?.body?.error?.code;
  const semibold = { fontFamily: fontFamily(locale, "semibold") };

  return (
    <Screen>
      <ScrollView contentContainerStyle={styles.body} keyboardShouldPersistTaps="handled">
        <Button kind="link" title={`‹ ${t("common.back")}`} onPress={() => router.back()} />
        <T variant="title" accessibilityRole="header">
          {restaurant.name}
        </T>
        {quote.data && !quoteErr ? (
          <T variant="muted">
            {slot
              ? slotText(t, locale, slot)
              : pickup
                ? t("how.readyIn", { minutes: quote.data.eta_minutes })
                : `${t("cart.eta", { minutes: quote.data.eta_minutes })} · ${t("cart.distance", { distance: formatDistance(locale, quote.data.bill.distance_m) })}`}
          </T>
        ) : null}
        {delayTexts(t, quote.data?.delays).map((d) => (
          <T key={d} style={styles.warn}>
            ⏱ {d}
          </T>
        ))}

        <View style={styles.box}>
          {group
            ? quote.data?.lines.map((l, n) => (
                <View key={n} style={styles.line}>
                  <VegMark veg={l.is_veg} />
                  <View style={styles.flex}>
                    <T>
                      {l.quantity} × {l.name}
                    </T>
                    <T variant="muted">{[l.options, t("group.for", { name: l.for_name ?? "" })].filter(Boolean).join(" · ")}</T>
                  </View>
                  <T style={styles.amount}>{formatMoney(locale, l.unit_price_paise * l.quantity)}</T>
                </View>
              ))
            : cart.items.map((i) => (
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
          {group && quote.data?.split ? <Split shares={quote.data.split} /> : null}
        </View>

        {group ? null : <StartGroup restaurantId={restaurant.id} />}

        <T style={semibold}>{t("how.title")}</T>
        <View style={styles.row}>
          <Choice on={!pickup} label={t("how.delivery")} onPress={() => setFulfilment("delivery")} />
          {quote.data?.pickup_available || pickup ? <Choice on={pickup} label={t("how.pickup")} onPress={() => setFulfilment("pickup")} /> : null}
        </View>
        {pickup ? (
          <View style={styles.box}>
            <T>{t("how.noFee")}</T>
            {counter ? (
              <>
                <T variant="muted">{t("how.from")}</T>
                <T style={semibold}>{counter.address || counter.area}</T>
                <T variant="muted">{t("how.away", { distance: formatDistance(locale, distanceM(place, counter)) })}</T>
                <Button
                  kind="link"
                  title={t("how.directions")}
                  onPress={() => void Linking.openURL(directionsUrl(counter.lat, counter.lng)).catch(() => undefined)}
                />
              </>
            ) : null}
          </View>
        ) : null}

        <T style={semibold}>{t("when.title")}</T>
        <View style={styles.row}>
          <Choice on={!slot} label={t("when.asap")} onPress={() => setSlot(null)} />
          <Choice on={!!slot} label={slot ? slotText(t, locale, slot) : t("when.later")} onPress={() => setTimeOpen(true)} />
        </View>
        {slot ? <T variant="muted">{t("when.changeHint")}</T> : null}

        {pickup ? null : (
          <View style={styles.box}>
            <T style={semibold}>{t("cart.address")}</T>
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
            <Check on={!!gift} label={t("gift.toggle")} onChange={(on) => changeGift(on ? EMPTY_GIFT : null)} />
            {gift ? <GiftFields value={gift} onChange={changeGift} showErrors={checkGift} /> : null}
          </View>
        )}
        <Field label={t("cart.note")} placeholder={t("cart.notePlaceholder")} value={note} onChangeText={setNote} maxLength={200} />

        {pickup ? null : (
          <>
            <T style={semibold}>{t("cart.tip")}</T>
            <View style={styles.row}>
              {TIPS.map((v) => (
                <Choice key={v} on={tip === v} label={v === 0 ? t("cart.noTip") : formatMoney(locale, v)} onPress={() => setTip(v)} />
              ))}
            </View>
          </>
        )}

        <T style={semibold}>{t("cart.payment")}</T>
        <View style={styles.row}>
          <Choice on={method === "online"} label={t("cart.online")} onPress={() => setPayment("online")} />
          {prepay ? null : <Choice on={method === "cod"} label={t("cart.cod")} onPress={() => setPayment("cod")} />}
          {canWallet ? (
            <Choice
              on={method === "wallet"}
              label={t("cart.wallet", { amount: formatMoney(locale, quote.data?.wallet_balance_paise ?? 0) })}
              onPress={() => setPayment("wallet")}
            />
          ) : null}
        </View>
        {pickup ? <T variant="muted">{t("how.prepay")}</T> : null}

        <View style={styles.box}>
          <T style={semibold}>{t("offer.title")}</T>
          {applied ? (
            <View style={styles.line}>
              <View style={styles.flex}>
                <T style={styles.good}>✓ {t("offer.applied", { code: applied.code })}</T>
                {bill && couponSaving(bill) ? <T variant="muted">{t("offer.youSave", { amount: formatMoney(locale, couponSaving(bill)) })}</T> : null}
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
          <Button kind="link" title={offerCount ? `${t("offer.seeAll")} (${offerCount})` : t("offer.haveCode")} onPress={() => setOffersOpen(true)} />
        </View>

        {quote.data?.member?.free_delivery_gap_paise ? (
          <T style={styles.warn}>
            {t("member.gap", { amount: formatMoney(locale, quote.data.member.free_delivery_gap_paise), name: quote.data.member.name })}
          </T>
        ) : quote.data?.member_offer && !quoteErr ? (
          <View style={styles.box}>
            <T>{t("member.offer", { name: quote.data.member_offer.name, saving: formatMoney(locale, quote.data.member_offer.saving_paise) })}</T>
            <T variant="muted">
              {t("member.price", { amount: formatMoney(locale, quote.data.member_offer.price_paise), days: quote.data.member_offer.days })}
            </T>
            <Button kind="link" title={t("member.see")} onPress={() => router.push("/membership")} />
          </View>
        ) : null}

        <View style={styles.box}>
          <T style={semibold}>{t("order.bill")}</T>
          {quoteErr ? (
            <>
              <T variant="error" accessibilityLiveRegion="polite">
                {quoteCode === "restaurant_closed" && !slot ? t("when.closedNow") : t(errorKey(quoteErr.body))}
              </T>
              {quoteCode === "restaurant_closed" || quoteCode === "slot_unavailable" ? (
                <Button kind="link" title={t("when.later")} onPress={() => setTimeOpen(true)} />
              ) : null}
            </>
          ) : bill ? (
            <BillDetails bill={bill} hints pickup={pickup} />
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
      <SlotSheet
        visible={timeOpen}
        restaurantId={restaurant.id}
        at={place}
        fulfilment={fulfilment}
        value={slot}
        onPick={setSlot}
        onClose={() => setTimeOpen(false)}
      />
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
          disabled={!bill || !!quoteErr || quote.isPlaceholderData}
        />
      </View>
    </Screen>
  );
}

const styles = StyleSheet.create({
  flex: { flex: 1 },
  loader: { marginTop: space.xl },
  center: { flex: 1, alignItems: "center", justifyContent: "center", gap: space.sm },
  body: { gap: space.md, paddingBottom: space.lg },
  box: { borderWidth: 1, borderColor: colors.border, borderRadius: radius.md, padding: space.md, gap: space.sm },
  line: { flexDirection: "row", alignItems: "center", gap: space.sm },
  amount: { minWidth: 64, textAlign: "right" },
  row: { flexDirection: "row", flexWrap: "wrap", gap: space.sm },
  good: { color: colors.success },
  footer: { paddingVertical: space.sm },
  warn: { color: "#8A5A00" },
});
