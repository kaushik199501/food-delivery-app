import type { Order, OrderStatus } from "@fd/api-client";
import { formatMoney, type MessageKey } from "@fd/i18n";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { router, useLocalSearchParams } from "expo-router";
import { useCallback, useEffect, useMemo, useState } from "react";
import { ActivityIndicator, Alert, Linking, ScrollView, StyleSheet, View } from "react-native";

import { BillDetails } from "@/components/BillDetails";
import { VegMark } from "@/components/food";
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

const STEPS: OrderStatus[] = ["placed", "accepted", "ready", "picked_up", "delivered"];
const STATUS_TEXT: Record<OrderStatus, MessageKey> = {
  awaiting_payment: "order.awaitingPayment",
  placed: "order.waiting",
  accepted: "order.preparing",
  ready: "order.ready",
  picked_up: "order.pickedUp",
  delivered: "order.delivered",
  rejected: "order.rejected",
  cancelled: "order.cancelled",
};
const STEP_TEXT: Record<string, MessageKey> = {
  placed: "order.placed",
  accepted: "order.accepted",
  ready: "order.ready",
  picked_up: "order.pickedUp",
  delivered: "order.delivered",
};

const isOpen = (s: OrderStatus) => s !== "delivered" && s !== "rejected" && s !== "cancelled";
const tracking = (s: OrderStatus) => s === "accepted" || s === "ready" || s === "picked_up";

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
    enabled: !!order.data && tracking(order.data.status),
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
      if (prev) qc.setQueryData<Order>(["order", id], { ...prev, status: "placed", payment_method: "cod" });
      return { prev };
    },
    onError: (_e, _v, ctx) => {
      if (ctx?.prev) qc.setQueryData(["order", id], ctx.prev);
      Alert.alert(t("common.error"));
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
  const reached = STEPS.indexOf(o.status);
  const semibold = { fontFamily: fontFamily(locale, "semibold") };

  return (
    <Screen>
      <ScrollView contentContainerStyle={styles.body}>
        <Button kind="link" title={`‹ ${t("order.backHome")}`} onPress={() => router.replace("/")} />
        <T variant="muted">{t("order.code", { code: o.code })}</T>
        <T variant="title" accessibilityRole="header" accessibilityLiveRegion="polite">
          {t(STATUS_TEXT[o.status])}
        </T>
        <T variant="muted">{o.restaurant_name}</T>
        {o.arrive_by && o.status !== "awaiting_payment" ? (
          <T style={semibold}>{t("order.arriveBy", { time: clockTime(locale, o.arrive_by) })}</T>
        ) : null}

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
            <Button kind="link" title={t("order.payCash")} loading={payCash.isPending} onPress={() => payCash.mutate()} />
          </View>
        ) : null}

        {o.delivery_otp && isOpen(o.status) && o.status !== "awaiting_payment" ? (
          <View style={styles.otp} accessible accessibilityLabel={t("order.deliveryOtp", { otp: o.delivery_otp.split("").join(" ") })}>
            <T>{t("order.deliveryOtp", { otp: "" }).replace(/[:：]\s*$/, "")}</T>
            <T style={[styles.otpDigits, semibold]}>{o.delivery_otp}</T>
          </View>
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

        {tracking(o.status) ? <RiderTracker order={o} rider={riderAt} searching={rider.data?.searching ?? !o.rider_id} /> : null}

        {isOpen(o.status) || o.status === "delivered" ? (
          <View style={styles.box}>
            {STEPS.map((s, i) => (
              <View key={s} style={styles.step}>
                <View style={[styles.dot, i <= reached && styles.dotOn]} />
                <T style={[styles.flex, i <= reached ? semibold : styles.muted]}>{t(STEP_TEXT[s]!)}</T>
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
              </View>
              <T>{formatMoney(locale, i.unit_price_paise * i.quantity)}</T>
            </View>
          ))}
          <View style={styles.divider} />
          <BillDetails bill={o.bill} />
          <T variant="muted">
            {o.payment_method === "cod" && o.payment_status === "pending"
              ? t("order.paidCash", { amount: formatMoney(locale, o.bill.total_paise) })
              : o.payment_status === "paid"
                ? t(o.payment_method === "wallet" ? "order.paidWallet" : "order.paidOnline")
                : ""}
          </T>
        </View>
      </ScrollView>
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
