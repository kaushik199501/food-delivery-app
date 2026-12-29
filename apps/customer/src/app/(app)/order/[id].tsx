import type { Order, OrderStatus } from "@fd/api-client";
import { directionsUrl, hasRider, isOpenStatus as isOpen, slotText, statusKey, stepKey, stepsOf } from "@fd/customer-core/orderKinds";
import { formatMoney } from "@fd/i18n";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { router, useLocalSearchParams } from "expo-router";
import { useCallback, useEffect, useMemo, useState } from "react";
import { ActivityIndicator, Alert, Linking, ScrollView, Share, StyleSheet, View } from "react-native";

import { BillDetails } from "@/components/BillDetails";
import { VegMark } from "@/components/food";
import { SlotSheet } from "@/components/SlotSheet";
import { Split } from "@/components/Group";
import { RiderTracker } from "@/components/tracker";
import { Button, Screen, T } from "@/components/ui";
import { reasonText } from "@fd/customer-core/reasons";
import { errorKey } from "@fd/customer-core/errors";
import { useI18n } from "@/lib/i18n";
import { useCart } from "@/lib/cart";
import { clockTime } from "@fd/customer-core/delays";
import { maskedCallUrl } from "@fd/customer-core/messages";
import { timeLeft } from "@fd/customer-core/payments";
import { payOnline } from "@/lib/payments";
import { reorderLines } from "@fd/customer-core/reorder";
import { type RiderPing, useOrderLive } from "@/lib/realtime";
import { api } from "@/lib/session";
import { colors, fontFamily, radius, space } from "@/lib/theme";

/**
 * Live order status. Changes and the rider's position arrive over the socket;
 * polling (5 s without the socket, 30 s with it) is the safety net.
 */
export default function OrderScreen() {
  const { id = "" } = useLocalSearchParams<{ id: string }>();
  const { t, locale } = useI18n();
  const qc = useQueryClient();
  const [ping, setPing] = useState<RiderPing | null>(null);

  const status = qc.getQueryData<Order>(["order", id])?.status;
  const live = useOrderLive(
    id,
    useMemo(
      () => ({
        onChange: () => {
          void qc.invalidateQueries({ queryKey: ["order", id] });
          void qc.invalidateQueries({ queryKey: ["orders"] });
        },
        onRider: setPing,
      }),
      [qc, id],
    ),
    status === undefined || isOpen(status),
  );

  const order = useQuery({
    queryKey: ["order", id],
    queryFn: async () => {
      const { data, error } = await api.orders.GET("/v1/orders/{id}", { params: { path: { id } } });
      if (error) throw new Error(error.error.message);
      return data;
    },
    refetchInterval: (q) => (q.state.data && isOpen(q.state.data.status) ? (live.connected ? 30_000 : 5000) : false),
  });

  // Where the rider is now; pushes keep it fresh between these reads.
  const rider = useQuery({
    queryKey: ["order", id, "rider"],
    queryFn: async () => {
      const { data, error } = await api.dispatch.GET("/v1/dispatch/orders/{orderID}/rider", { params: { path: { orderID: id } } });
      if (error || !data) return null;
      return data;
    },
    enabled: !!order.data && hasRider(order.data),
    refetchInterval: live.connected ? 60_000 : 10_000,
  });
  // Masked call: our number plus a PIN, so neither side sees the other's number.
  const call = useMutation({
    mutationFn: async () => {
      const { data, error } = await api.notify.POST("/v1/notify/calls", { body: { order_id: id } });
      if (error) throw new Error(error.error.code);
      return data;
    },
    onSuccess: (c) => {
      Linking.openURL(maskedCallUrl(c.number, c.pin)).catch(() => {});
    },
  });

  const fromApi = rider.data && rider.data.lat !== undefined && rider.data.lng !== undefined ? { lat: rider.data.lat, lng: rider.data.lng } : null;
  const riderAt = ping ?? fromApi;

  const stepTime = useCallback(
    (s: OrderStatus) => {
      const at = order.data?.history?.find((h) => h.status === s)?.at;
      return at ? new Intl.DateTimeFormat(`${locale}-IN`, { hour: "numeric", minute: "2-digit" }).format(new Date(at)) : "";
    },
    [order.data, locale],
  );

  // Optimistic cancel: the screen shows "Cancelled" at once and rolls back if the server refuses.
  const cancel = useMutation({
    mutationFn: async (refundTo?: "source" | "wallet") => {
      const { data, error } = await api.orders.POST("/v1/orders/{id}/cancel", {
        params: { path: { id } },
        body: { reason: t("order.cancelReason"), ...(refundTo ? { refund_to: refundTo } : {}) },
      });
      if (error) throw new Error(error.error.message);
      return data;
    },
    onMutate: async () => {
      await qc.cancelQueries({ queryKey: ["order", id] });
      const prev = qc.getQueryData<Order>(["order", id]);
      if (prev) qc.setQueryData<Order>(["order", id], { ...prev, status: "cancelled" });
      return { prev };
    },
    onError: (_e, _v, ctx) => {
      if (ctx?.prev) qc.setQueryData(["order", id], ctx.prev);
      Alert.alert(t("common.error"));
    },
    onSettled: () => qc.invalidateQueries({ queryKey: ["order", id] }),
  });

  // Paying: the in-app browser opens; the server's answer afterwards is the truth.
  const [payMsg, setPayMsg] = useState<string | null>(null);
  const pay = useMutation({
    mutationFn: () => payOnline(id),
    onSuccess: (r) => {
      if (r.order) qc.setQueryData(["order", id], r.order);
      setPayMsg(r.order?.payment_status === "paid" ? null : r.code ? t(errorKey({ error: { code: r.code } })) : t("order.paymentFailed"));
      void qc.invalidateQueries({ queryKey: ["orders"] });
    },
    onError: () => setPayMsg(t("common.offline")),
  });
  // Switching to cash shows "waiting for the restaurant" at once; rolls back if refused.
  const payCash = useMutation({
    mutationFn: async () => {
      const { data, error } = await api.orders.POST("/v1/orders/{id}/pay-cash", { params: { path: { id } } });
      if (error) throw new Error(error.error.message);
      return data;
    },
    onMutate: async () => {
      await qc.cancelQueries({ queryKey: ["order", id] });
      const prev = qc.getQueryData<Order>(["order", id]);
      if (prev) qc.setQueryData<Order>(["order", id], { ...prev, status: prev.scheduled_for ? "scheduled" : "placed", payment_method: "cod" });
      return { prev };
    },
    onError: (_e, _v, ctx) => {
      if (ctx?.prev) qc.setQueryData(["order", id], ctx.prev);
      Alert.alert(t("common.error"));
    },
    onSettled: () => qc.invalidateQueries({ queryKey: ["order", id] }),
  });

  // A new time shows at once; it goes back if the server refuses.
  const [moving, setMoving] = useState(false);
  const move = useMutation({
    mutationFn: async (scheduled_for: string) => {
      const { error } = await api.orders.POST("/v1/orders/{id}/schedule", { params: { path: { id } }, body: { scheduled_for } });
      if (error) throw Object.assign(new Error(error.error.message), { body: error });
    },
    onMutate: async (scheduled_for: string) => {
      await qc.cancelQueries({ queryKey: ["order", id] });
      const prev = qc.getQueryData<Order>(["order", id]);
      if (prev) qc.setQueryData<Order>(["order", id], { ...prev, scheduled_for });
      return { prev };
    },
    onError: (e: Error & { body?: { error?: { code?: string } } }, _v, ctx) => {
      if (ctx?.prev) qc.setQueryData(["order", id], ctx.prev);
      Alert.alert(t(errorKey(e.body)));
    },
    onSettled: () => qc.invalidateQueries({ queryKey: ["order", id] }),
  });

  // Countdowns (unpaid order, free-cancel time), ticking once a second.
  const ticking = order.data?.status === "awaiting_payment" || !!order.data?.cancel_until;
  const [now, setNow] = useState(() => Date.now());
  useEffect(() => {
    if (!ticking) return;
    const h = setInterval(() => setNow(Date.now()), 1000);
    return () => clearInterval(h);
  }, [ticking]);

  // "Order again": today's menu and prices; dishes that are gone are named.
  const [reordering, setReordering] = useState(false);
  async function reorder(o: Order) {
    setReordering(true);
    try {
      const page = await qc.fetchQuery({
        queryKey: ["restaurant", o.restaurant_id],
        queryFn: async () => {
          const { data, error } = await api.catalog.GET("/v1/restaurants/{id}", { params: { path: { id: o.restaurant_id } } });
          if (error) throw new Error(error.error.message);
          return data;
        },
        staleTime: 60_000,
      });
      const { items, missing } = reorderLines(o, page);
      if (!items.length) {
        Alert.alert(t("order.reorderNone"));
        return;
      }
      useCart.setState({ restaurant: { id: o.restaurant_id, name: o.restaurant_name }, items });
      router.push("/cart");
      if (missing.length) Alert.alert(t("order.reorderMissing", { names: missing.join(", ") }));
    } catch {
      Alert.alert(t("common.offline"));
    } finally {
      setReordering(false);
    }
  }

  function askCancel(o: Order) {
    const refundable = o.payment_status === "paid" && o.payment_method === "online";
    if (!refundable) {
      Alert.alert(t("order.cancel"), undefined, [
        { text: t("common.back"), style: "cancel" },
        { text: t("order.cancel"), style: "destructive", onPress: () => cancel.mutate(undefined) },
      ]);
      return;
    }
    Alert.alert(t("order.cancel"), t("order.refundWhere", { amount: formatMoney(locale, o.bill.total_paise) }), [
      { text: t("order.refundToWallet"), onPress: () => cancel.mutate("wallet") },
      { text: t("order.refundToSource"), onPress: () => cancel.mutate("source") },
      { text: t("common.back"), style: "cancel" },
    ]);
  }

  if (order.isPending) {
    return (
      <Screen>
        <ActivityIndicator style={styles.loader} size="large" color={colors.brand} />
      </Screen>
    );
  }
  if (!order.data) {
    return (
      <Screen>
        <View style={styles.center}>
          <T>{t("common.error")}</T>
          <Button kind="link" title={t("common.retry")} onPress={() => order.refetch()} />
        </View>
      </Screen>
    );
  }

  const o = order.data;
  const pickup = o.fulfilment === "pickup";
  const brought = o.fulfilment === "restaurant"; // a party the restaurant brings itself
  const steps = stepsOf(o);
  const reached = steps.indexOf(o.status);
  const semibold = { fontFamily: fontFamily(locale, "semibold") };

  return (
    <Screen>
      <ScrollView contentContainerStyle={styles.body}>
        <Button kind="link" title={`‹ ${t("order.backHome")}`} onPress={() => router.replace("/")} />
        <T variant="muted">{t("order.code", { code: o.code })}</T>
        <T variant="title" accessibilityRole="header" accessibilityLiveRegion="polite">
          {t(statusKey(o.status, o.fulfilment))}
        </T>
        <T variant="muted">{o.restaurant_name}</T>
        {!isOpen(o.status) ? null : o.scheduled_for && !o.party_id ? (
          <T style={semibold}>{slotText(t, locale, o.scheduled_for)}</T>
        ) : o.arrive_by && o.status !== "awaiting_payment" ? (
          <T style={semibold}>{t(pickup ? "how.readyBy" : "order.arriveBy", { time: clockTime(locale, o.arrive_by) })}</T>
        ) : null}

        {o.receiver ? <T>{t("gift.for", { name: o.receiver.name })}</T> : null}

        {o.status === "awaiting_payment" ? (
          <View style={styles.payBox}>
            {timeLeft(o.payment_expires_at, now) ? (
              <T accessibilityLiveRegion="polite">{t("order.payBy", { time: timeLeft(o.payment_expires_at, now)! })}</T>
            ) : null}
            {payMsg ? (
              <T variant="error" accessibilityLiveRegion="polite">
                {payMsg}
              </T>
            ) : null}
            <Button
              title={t("order.payNow", { amount: formatMoney(locale, o.bill.total_paise) })}
              loading={pay.isPending}
              onPress={() => {
                setPayMsg(null);
                pay.mutate();
              }}
            />
            {pickup || o.hide_bill ? null : <Button kind="link" title={t("order.payCash")} loading={payCash.isPending} onPress={() => payCash.mutate()} />}
          </View>
        ) : null}

        {o.status === "scheduled" ? (
          <View style={styles.box}>
            <T>{t("when.changeHint")}</T>
            <Button kind="link" title={t("when.change")} loading={move.isPending} onPress={() => setMoving(true)} />
          </View>
        ) : null}

        {o.track_url && o.receiver && isOpen(o.status) && o.status !== "awaiting_payment" ? (
          <View style={styles.box}>
            <T>{t("gift.shareHint", { name: o.receiver.name })}</T>
            <Button
              title={t("gift.share")}
              onPress={() => void Share.share({ message: t("gift.shareText", { name: o.receiver!.name, url: o.track_url! }) }).catch(() => undefined)}
            />
          </View>
        ) : null}

        {o.delivery_otp && isOpen(o.status) && o.status !== "awaiting_payment" ? (
          <View style={styles.otp} accessible accessibilityLabel={pickup || brought ? `${t(brought ? "party.doorCode" : "how.code")}: ${o.delivery_otp.split("").join(" ")}` : t("order.deliveryOtp", { otp: o.delivery_otp.split("").join(" ") })}>
            <T>{pickup ? t("how.code") : brought ? t("party.doorCode") : t("order.deliveryOtp", { otp: "" }).replace(/[:：]\s*$/, "")}</T>
            <T style={[styles.otpDigits, semibold]}>{o.delivery_otp}</T>
          </View>
        ) : null}

        {pickup && isOpen(o.status) && o.status !== "awaiting_payment" ? (
          <Button title={t("how.directions")} onPress={() => void Linking.openURL(directionsUrl(o.restaurant_lat, o.restaurant_lng)).catch(() => undefined)} />
        ) : null}

        {o.rider_id && isOpen(o.status) ? (
          <View style={styles.box}>
            <T style={semibold}>{t("order.riderContact")}</T>
            <View style={styles.contact}>
              <View style={styles.flex}>
                <Button
                  title={t("order.chatRider")}
                  onPress={() => router.push({ pathname: "/chat", params: { thread: `order:${o.id}` } })}
                />
              </View>
              <View style={styles.flex}>
                <Button title={t("order.callRider")} loading={call.isPending} onPress={() => call.mutate()} />
              </View>
            </View>
            {call.data ? <T variant="muted">{t("order.callPin", { number: call.data.number, pin: call.data.pin })}</T> : null}
            {call.isError ? <T variant="error">{t("order.callFailed")}</T> : null}
            <T variant="muted">{t("order.numbersHidden")}</T>
          </View>
        ) : null}

        {hasRider(o) ? <RiderTracker order={o} rider={riderAt} searching={rider.data?.searching ?? !o.rider_id} otherStopFirst={rider.data?.other_stop_first} /> : null}

        {isOpen(o.status) || o.status === "delivered" ? (
          <View style={styles.box}>
            {steps.map((s, i) => (
              <View key={s} style={styles.step}>
                <View style={[styles.dot, i <= reached && styles.dotOn]} />
                <T style={[styles.flex, i <= reached ? semibold : styles.muted]}>{t(stepKey(s, o.fulfilment))}</T>
                {i <= reached ? <T variant="muted">{stepTime(s)}</T> : null}
              </View>
            ))}
          </View>
        ) : (
          <View style={styles.box}>
            {o.fault === "restaurant" ? <T>{t("order.fault.restaurant")}</T> : null}
            {o.fault === "rider" || o.fault === "platform" ? <T>{t("order.fault.ours")}</T> : null}
            {reasonText(o.cancel_reason, t) ? <T variant="muted">{reasonText(o.cancel_reason, t)}</T> : null}
            {o.fault === "customer" && o.payment_status === "paid" && !o.refund_paise ? <T>{t("order.noRefundLate")}</T> : null}
            {o.payment_status === "refunded" ? (
              <T>
                {o.refund_to === "wallet" || o.payment_method === "wallet"
                  ? t("order.refundedWallet", { amount: formatMoney(locale, o.refund_paise || o.bill.total_paise) })
                  : o.refund_to === "source"
                    ? t("order.refundedSource", { amount: formatMoney(locale, o.refund_paise || o.bill.total_paise) })
                    : t("order.refunded")}
              </T>
            ) : null}
          </View>
        )}

        <View style={styles.box}>
          <T style={semibold}>{t("order.items")}</T>
          {o.items.map((i, n) => (
            <View key={`${i.item_id}-${n}`} style={styles.line}>
              <VegMark veg={i.is_veg} />
              <View style={styles.flex}>
                <T>
                  {i.quantity} × {i.name}
                </T>
                {i.options ? <T variant="muted">{i.options}</T> : null}
                {i.for_name ? <T variant="muted">{t("group.for", { name: i.for_name })}</T> : null}
              </View>
              <T>{formatMoney(locale, i.unit_price_paise * i.quantity)}</T>
            </View>
          ))}
          <View style={styles.divider} />
          <BillDetails bill={o.bill} pickup={pickup || brought} />
          {o.split ? <Split shares={o.split} /> : null}
          <T variant="muted">
            {o.payment_method === "cod" && o.payment_status === "pending"
              ? t("order.paidCash", { amount: formatMoney(locale, o.bill.total_paise) })
              : o.payment_status === "paid"
                ? t(o.party_id ? "party.paid" : o.payment_method === "wallet" ? "order.paidWallet" : "order.paidOnline")
                : ""}
          </T>
        </View>
      </ScrollView>
      <SlotSheet
        visible={moving}
        restaurantId={o.restaurant_id}
        at={{ lat: o.delivery_lat ?? o.restaurant_lat, lng: o.delivery_lng ?? o.restaurant_lng }}
        fulfilment={pickup ? "pickup" : "delivery"}
        value={o.scheduled_for}
        onPick={(at) => move.mutate(at)}
        onClose={() => setMoving(false)}
      />
      {!isOpen(o.status) ? (
        <View style={styles.footer}>
          {o.status === "delivered" ? (
            <Button title={t("rate.cta")} onPress={() => router.push({ pathname: "/rate/[id]", params: { id: o.id } })} />
          ) : null}
          <Button title={t("order.reorder")} loading={reordering} onPress={() => void reorder(o)} />
          <Button kind="link" title={t("order.getHelp")} onPress={() => router.push({ pathname: "/help/[id]", params: { id: o.id } })} />
        </View>
      ) : o.can_cancel && (!o.cancel_until || timeLeft(o.cancel_until, now)) ? (
        <View style={styles.footer}>
          {o.cancel_until && timeLeft(o.cancel_until, now) ? (
            <T variant="muted">{t("order.freeCancel", { time: timeLeft(o.cancel_until, now)! })}</T>
          ) : null}
          <Button kind="link" title={t("order.cancel")} loading={cancel.isPending} onPress={() => askCancel(o)} />
        </View>
      ) : o.status === "accepted" || o.status === "ready" ? (
        <View style={styles.footer}>
          <T variant="muted" style={styles.centerText}>
            {t("order.cantCancel")}
          </T>
          <Button kind="link" title={t("order.getHelp")} onPress={() => router.push({ pathname: "/help/[id]", params: { id: o.id } })} />
        </View>
      ) : (
        <View style={styles.footer}>
          <Button kind="link" title={t("order.getHelp")} onPress={() => router.push({ pathname: "/help/[id]", params: { id: o.id } })} />
        </View>
      )}
    </Screen>
  );
}

const styles = StyleSheet.create({
  flex: { flex: 1 },
  loader: { marginTop: space.xl },
  center: { alignItems: "center", marginTop: space.xl, gap: space.sm },
  body: { gap: space.md, paddingBottom: space.lg },
  payBox: { backgroundColor: "#FFF4E5", borderRadius: radius.md, padding: space.md, gap: space.sm },
  otp: { backgroundColor: "#FFF4E5", borderRadius: radius.md, padding: space.md, alignItems: "center", gap: space.xs },
  otpDigits: { fontSize: 36, letterSpacing: 8 },
  box: { borderWidth: 1, borderColor: colors.border, borderRadius: radius.md, padding: space.md, gap: space.sm },
  step: { flexDirection: "row", alignItems: "center", gap: space.sm },
  dot: { width: 14, height: 14, borderRadius: 7, borderWidth: 2, borderColor: colors.border },
  dotOn: { backgroundColor: colors.veg, borderColor: colors.veg },
  muted: { color: colors.textMuted },
  line: { flexDirection: "row", alignItems: "center", gap: space.sm },
  divider: { height: 1, backgroundColor: colors.border },
  contact: { flexDirection: "row", gap: space.sm },
  footer: { alignItems: "center", paddingBottom: space.sm, gap: space.xs },
  centerText: { textAlign: "center" },
});
