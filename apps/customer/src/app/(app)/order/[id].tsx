import type { Order, OrderStatus } from "@fd/api-client";
import { formatMoney, type MessageKey } from "@fd/i18n";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { router, useLocalSearchParams } from "expo-router";
import { ActivityIndicator, Alert, ScrollView, StyleSheet, View } from "react-native";

import { VegMark } from "@/components/food";
import { Button, Screen, T } from "@/components/ui";
import { useI18n } from "@/lib/i18n";
import { api } from "@/lib/session";
import { colors, fontFamily, radius, space } from "@/lib/theme";

const STEPS: OrderStatus[] = ["placed", "accepted", "ready", "picked_up", "delivered"];
const STATUS_TEXT: Record<OrderStatus, MessageKey> = {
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

/** Live order status. Refreshes every 5 s while the order is open (realtime push replaces polling in #7). */
export default function OrderScreen() {
  const { id = "" } = useLocalSearchParams<{ id: string }>();
  const { t, locale } = useI18n();
  const qc = useQueryClient();

  const order = useQuery({
    queryKey: ["order", id],
    queryFn: async () => {
      const { data, error } = await api.orders.GET("/v1/orders/{id}", { params: { path: { id } } });
      if (error) throw new Error(error.error.message);
      return data;
    },
    refetchInterval: (q) => (q.state.data && isOpen(q.state.data.status) ? 5000 : false),
  });

  // Optimistic cancel: the screen shows "Cancelled" at once and rolls back if the server refuses.
  const cancel = useMutation({
    mutationFn: async () => {
      const { data, error } = await api.orders.POST("/v1/orders/{id}/cancel", {
        params: { path: { id } },
        body: { reason: t("order.cancelReason") },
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

        {o.delivery_otp && isOpen(o.status) ? (
          <View style={styles.otp} accessible accessibilityLabel={t("order.deliveryOtp", { otp: o.delivery_otp.split("").join(" ") })}>
            <T>{t("order.deliveryOtp", { otp: "" }).replace(/[:：]\s*$/, "")}</T>
            <T style={[styles.otpDigits, semibold]}>{o.delivery_otp}</T>
          </View>
        ) : null}

        {isOpen(o.status) || o.status === "delivered" ? (
          <View style={styles.box}>
            {STEPS.map((s, i) => (
              <View key={s} style={styles.step}>
                <View style={[styles.dot, i <= reached && styles.dotOn]} />
                <T style={i <= reached ? semibold : styles.muted}>{t(STEP_TEXT[s]!)}</T>
              </View>
            ))}
          </View>
        ) : (
          <View style={styles.box}>
            {o.cancel_reason ? <T>{o.cancel_reason}</T> : null}
            {o.payment_status === "refunded" ? <T>{t("order.refunded")}</T> : null}
          </View>
        )}

        <View style={styles.box}>
          <T style={semibold}>{t("order.items")}</T>
          {o.items.map((i) => (
            <View key={i.item_id} style={styles.line}>
              <VegMark veg={i.is_veg} />
              <T style={styles.flex}>
                {i.quantity} × {i.name}
              </T>
              <T>{formatMoney(locale, i.unit_price_paise * i.quantity)}</T>
            </View>
          ))}
          <View style={styles.divider} />
          <View style={styles.line}>
            <T style={[styles.flex, semibold]}>{t("cart.toPay")}</T>
            <T style={semibold}>{formatMoney(locale, o.bill.total_paise)}</T>
          </View>
          <T variant="muted">
            {o.payment_method === "cod" && o.payment_status === "pending"
              ? t("order.paidCash", { amount: formatMoney(locale, o.bill.total_paise) })
              : o.payment_status === "paid"
                ? t("order.paidOnline")
                : ""}
          </T>
        </View>
      </ScrollView>
      {o.status === "placed" ? (
        <View style={styles.footer}>
          <Button
            kind="link"
            title={t("order.cancel")}
            loading={cancel.isPending}
            onPress={() =>
              Alert.alert(t("order.cancel"), undefined, [
                { text: t("common.back"), style: "cancel" },
                { text: t("order.cancel"), style: "destructive", onPress: () => cancel.mutate() },
              ])
            }
          />
        </View>
      ) : null}
    </Screen>
  );
}

const styles = StyleSheet.create({
  flex: { flex: 1 },
  loader: { marginTop: space.xl },
  center: { alignItems: "center", marginTop: space.xl, gap: space.sm },
  body: { gap: space.md, paddingBottom: space.lg },
  otp: { backgroundColor: "#FFF4E5", borderRadius: radius.md, padding: space.md, alignItems: "center", gap: space.xs },
  otpDigits: { fontSize: 36, letterSpacing: 8 },
  box: { borderWidth: 1, borderColor: colors.border, borderRadius: radius.md, padding: space.md, gap: space.sm },
  step: { flexDirection: "row", alignItems: "center", gap: space.sm },
  dot: { width: 14, height: 14, borderRadius: 7, borderWidth: 2, borderColor: colors.border },
  dotOn: { backgroundColor: colors.veg, borderColor: colors.veg },
  muted: { color: colors.textMuted },
  line: { flexDirection: "row", alignItems: "center", gap: space.sm },
  divider: { height: 1, backgroundColor: colors.border },
  footer: { alignItems: "center", paddingBottom: space.sm },
});
