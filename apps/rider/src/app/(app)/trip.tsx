import type { Order, Unreachable } from "@fd/api-client";
import { clockTime } from "@fd/customer-core/delays";
import { slotTimes } from "@fd/customer-core/orderKinds";
import { formatMoney } from "@fd/i18n";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { router } from "expo-router";
import { useState } from "react";
import { Linking, Pressable, ScrollView, StyleSheet, TextInput, View } from "react-native";

import { DoorWait } from "@/components/DoorWait";
import { SOSButton } from "@/components/SOSButton";
import { Button, Card, Notice, Screen, T } from "@/components/ui";
import { errorKey } from "@/lib/errors";
import { useI18n } from "@/lib/i18n";
import { useOutbox } from "@/lib/outbox";
import { maskedCallUrl } from "@/lib/messages";
import { isNetworkError } from "@/lib/queue";
import { api } from "@/lib/session";
import { colors, radius, space, touch } from "@/lib/theme";
import { cashToCollect, currentOrder, navigationUrls, nextStop, stepOf, stopDone } from "@/lib/trip";

async function navigate(lat: number, lng: number, label: string) {
  const { primary, fallback } = navigationUrls(lat, lng, label);
  try {
    await Linking.openURL(primary);
  } catch {
    await Linking.openURL(fallback).catch(() => undefined);
  }
}

/** One step at a time: go to the restaurant, then to the customer. With two orders, the stops in order. */
export default function TripScreen() {
  const { t, locale } = useI18n();
  const qc = useQueryClient();
  const [otp, setOtp] = useState("");
  const [error, setError] = useState<string | null>(null);
  const [finished, setFinished] = useState<Order | null>(null);
  const [queued, setQueued] = useState<string | null>(null);
  const [picked, setPicked] = useState<string | null>(null);
  const [closedDoor, setClosedDoor] = useState<Unreachable | null>(null);

  const trip = useQuery({
    queryKey: ["trip"],
    queryFn: async () => {
      const [{ data, error: e }, plan] = await Promise.all([api.orders.GET("/v1/rider/orders"), api.dispatch.GET("/v1/dispatch/rider/trip")]);
      if (e || !data) throw new Error("trip");
      return { orders: data.orders, stops: plan.data?.stops ?? [], pay: plan.data?.payout_paise ?? 0 };
    },
    // The restaurant marks food ready and hands it over on its side: keep in step.
    refetchInterval: 10_000,
  });

  // Masked call: our number plus a PIN, so neither side sees the other's number.
  const call = useMutation({
    mutationFn: async (orderId: string) => {
      const { data, error: e } = await api.notify.POST("/v1/notify/calls", { body: { order_id: orderId } });
      if (e || !data) throw new Error("call");
      return data;
    },
    onSuccess: (c) => void Linking.openURL(maskedCallUrl(c.number, c.pin)).catch(() => undefined),
  });

  const deliver = useMutation({
    mutationFn: async (o: Order) => {
      try {
        const { data, error: body } = await api.orders.POST("/v1/orders/{id}/deliver", { params: { path: { id: o.id } }, body: { otp } });
        if (body || !data) throw Object.assign(new Error("deliver"), { body });
        return data;
      } catch (e) {
        // No signal: keep it and send it when the phone is back online.
        if (!isNetworkError(e)) throw e;
        await useOutbox.getState().add({ kind: "deliver", orderId: o.id, code: o.code, otp, at: Date.now() });
        setQueued(o.code);
        return o;
      }
    },
    onSuccess: (o) => {
      setFinished(o);
      setOtp("");
      void qc.invalidateQueries({ queryKey: ["home"] });
      void qc.invalidateQueries({ queryKey: ["trip"] });
    },
    onError: (e: Error & { body?: unknown }) => setError(t(errorKey(e.body))),
  });

  const goOn = () => {
    setFinished(null);
    setQueued(null);
    setClosedDoor(null);
    setPicked(null);
    void qc.invalidateQueries({ queryKey: ["trip"] });
  };
  // What is left after the order just closed (its new status may not be here yet).
  const closed = finished?.id ?? closedDoor?.order_id;
  const orders = (trip.data?.orders ?? []).filter((x) => x.id !== closed);
  const onward = currentOrder(orders, trip.data?.stops ?? []);
  const leave = onward ? (
    <Button title={t("rider.stops.next")} onPress={goOn} />
  ) : (
    <Button title={t("rider.trip.backHome")} onPress={() => router.replace("/")} />
  );

  const money = (p: number) => formatMoney(locale, p);

  if (closedDoor) {
    return (
      <Screen>
        <View style={styles.center}>
          <T variant="title">{t("rider.door.closedTitle")}</T>
          <T>{closedDoor.outcome === "return" ? t("rider.door.closedReturn") : t("rider.door.closedDiscard")}</T>
          <T variant="muted">{t("rider.door.closedPaid")}</T>
          {leave}
        </View>
      </Screen>
    );
  }

  if (finished) {
    return (
      <Screen>
        <View style={styles.center}>
          <T variant="title">{queued ? t("rider.queue.savedTitle") : t("rider.trip.doneTitle")}</T>
          <T variant="muted">{queued ? t("rider.queue.savedBody", { code: queued }) : t("rider.trip.doneBody", { code: finished.code })}</T>
          {leave}
        </View>
      </Screen>
    );
  }

  const stops = trip.data?.stops ?? [];
  const o = currentOrder(orders, stops, picked);
  if (!o) {
    return (
      <Screen>
        <View style={styles.center}>
          <T>{trip.isLoading ? t("common.wait") : t("rider.trip.none")}</T>
          <Button kind="outline" title={t("rider.trip.backHome")} onPress={() => router.replace("/")} />
        </View>
      </Screen>
    );
  }

  const step = stepOf(o);
  const cash = cashToCollect(o);

  return (
    <Screen>
      <ScrollView contentContainerStyle={styles.body}>
        <Button kind="link" title={`‹ ${t("common.back")}`} onPress={() => (router.canGoBack() ? router.back() : router.replace("/"))} />
        {stops.length > 2 ? (
          <Card>
            <View style={styles.stopRow}>
              <T variant="title" style={styles.flex}>
                {t("rider.stops.title")}
              </T>
              <T style={styles.pay}>{t("rider.stops.pay", { amount: money(trip.data?.pay ?? 0) })}</T>
            </View>
            {stops.map((s, i) => {
              const done = stopDone(s, orders);
              const next = nextStop(orders, stops) === s;
              const time = s.by ? clockTime(locale, s.by) : "";
              return (
                <Pressable
                  key={`${s.kind}-${s.order_id}`}
                  accessibilityRole="button"
                  accessibilityState={{ selected: s.order_id === o.id, disabled: done }}
                  disabled={done}
                  onPress={() => {
                    setPicked(s.order_id);
                    setOtp("");
                    setError(null);
                  }}
                  style={[styles.stopRow, styles.stop, next && styles.stopNext]}
                >
                  <View style={[styles.stopNum, done && styles.stopDone]}>
                    <T style={done ? styles.stopNumDone : styles.stopNumText}>{done ? "✓" : i + 1}</T>
                  </View>
                  <View style={styles.flex}>
                    <T style={next ? styles.pay : undefined}>{t(s.kind === "pickup" ? "rider.stops.pickup" : "rider.stops.drop", { code: s.order_code })}</T>
                    <T variant="muted">
                      {done ? t("rider.stops.done") : time ? t(s.kind === "pickup" ? "rider.stops.ready" : "rider.stops.by", { time }) : ""}
                    </T>
                  </View>
                </Pressable>
              );
            })}
            <T variant="muted">{t("rider.stops.hint")}</T>
            <T variant="muted">{t("rider.stops.mark")}</T>
          </Card>
        ) : null}
        <View style={styles.steps} accessibilityRole="progressbar" accessibilityValue={{ min: 1, max: 2, now: step === "to_restaurant" ? 1 : 2 }}>
          <View style={[styles.stepDot, styles.stepOn]} />
          <View style={[styles.stepLine, step !== "to_restaurant" && styles.stepOn]} />
          <View style={[styles.stepDot, step !== "to_restaurant" && styles.stepOn]} />
        </View>
        <T variant="muted">{t("rider.trip.order", { code: o.code })}</T>

        {step === "cancelled" ? (
          <Card>
            <T variant="title">{t("rider.trip.cancelled")}</T>
            <Button title={t("rider.trip.backHome")} onPress={() => router.replace("/")} />
          </Card>
        ) : null}

        {step === "to_restaurant" ? (
          <>
            <T variant="title" accessibilityRole="header">
              {t("rider.trip.toRestaurant")}
            </T>
            <Card>
              <T style={styles.place}>{o.restaurant_name}</T>
              <Button title={t("rider.trip.navigate")} onPress={() => void navigate(o.restaurant_lat, o.restaurant_lng, o.restaurant_name)} />
            </Card>
            <Card accent>
              <T variant="muted">{t("rider.trip.pickupCode")}</T>
              <T style={styles.code} accessibilityLabel={o.pickup_otp?.split("").join(" ")}>
                {o.pickup_otp ?? "····"}
              </T>
              <T variant="muted">{o.status === "ready" ? t("rider.trip.foodReady") : t("rider.trip.foodCooking")}</T>
            </Card>
            <Card>
              <T variant="muted">{t("rider.trip.items")}</T>
              {o.items.map((l, n) => (
                <T key={`${l.item_id}-${n}`}>
                  {l.quantity} × {l.name}
                  {l.options ? ` (${l.options})` : ""}
                </T>
              ))}
            </Card>
          </>
        ) : null}

        {step === "to_customer" ? (
          <>
            <T variant="title" accessibilityRole="header">
              {t("rider.trip.toCustomer")}
            </T>
            <Card>
              {o.receiver ? <T style={styles.place}>{t("rider.trip.receiver", { name: o.receiver.name })}</T> : null}
              {o.scheduled_for ? <T>{t("rider.trip.promised", slotTimes(locale, o.scheduled_for))}</T> : null}
              <T style={styles.place}>{o.delivery_address}</T>
              {o.delivery_note ? <T style={styles.note}>{o.delivery_note}</T> : null}
              {o.delivery_lat !== undefined && o.delivery_lng !== undefined ? (
                <Button
                  title={t("rider.trip.navigate")}
                  onPress={() => void navigate(o.delivery_lat as number, o.delivery_lng as number, o.delivery_address ?? "")}
                />
              ) : null}
            </Card>
            <Card>
              {/* The food is for someone else: ring the person at the door, not the one who paid. */}
              {o.receiver?.phone ? (
                <Button
                  title={t("rider.trip.callReceiver", { name: o.receiver.name })}
                  onPress={() => void Linking.openURL(`tel:${o.receiver!.phone}`).catch(() => undefined)}
                />
              ) : null}
              <View style={styles.contact}>
                <View style={styles.flex}>
                  <Button kind="outline" title={t("rider.trip.chat")} onPress={() => router.push({ pathname: "/chat", params: { thread: `order:${o.id}` } })} />
                </View>
                <View style={styles.flex}>
                  <Button kind="outline" title={t("rider.trip.call")} loading={call.isPending} onPress={() => call.mutate(o.id)} />
                </View>
              </View>
              {call.data ? <T variant="muted">{t("order.callPin", { number: call.data.number, pin: call.data.pin })}</T> : null}
              {call.isError ? <T variant="error">{t("order.callFailed")}</T> : null}
            </Card>
            {cash > 0 ? (
              <View style={styles.cash}>
                <T style={styles.cashText}>{t("rider.trip.collectCash", { amount: money(cash) })}</T>
              </View>
            ) : (
              <T variant="muted">{t("rider.trip.paidOnline")}</T>
            )}
            <Card accent>
              <T>{t("rider.trip.askOtp")}</T>
              <TextInput
                value={otp}
                onChangeText={(v) => {
                  setOtp(v.replace(/\D/g, "").slice(0, 4));
                  setError(null);
                }}
                keyboardType="number-pad"
                maxLength={4}
                placeholder="0000"
                placeholderTextColor={colors.border}
                accessibilityLabel={t("rider.trip.askOtp")}
                style={[styles.otp, error ? styles.otpError : null]}
              />
              {error ? (
                <T variant="error" accessibilityLiveRegion="polite">
                  {error}
                </T>
              ) : null}
              <Button title={t("rider.trip.delivered")} disabled={otp.length !== 4} loading={deliver.isPending} onPress={() => deliver.mutate(o)} />
            </Card>
            <Notice tone="info">
              <T variant="muted">{t("rider.door.ask")}</T>
              <DoorWait orderId={o.id} code={o.code} onClosed={setClosedDoor} />
            </Notice>
          </>
        ) : null}
        <SOSButton />
      </ScrollView>
    </Screen>
  );
}

const styles = StyleSheet.create({
  flex: { flex: 1 },
  stopRow: { flexDirection: "row", alignItems: "center", gap: space.md },
  stop: { minHeight: touch, padding: space.sm, borderRadius: radius.md },
  stopNext: { backgroundColor: colors.surface },
  stopNum: { width: 28, height: 28, borderRadius: 14, borderWidth: 1.5, borderColor: colors.border, alignItems: "center", justifyContent: "center" },
  stopDone: { backgroundColor: colors.brand, borderColor: colors.brand },
  stopNumText: { fontWeight: "600" },
  stopNumDone: { fontWeight: "600", color: "#fff" },
  pay: { fontWeight: "700" },
  contact: { flexDirection: "row", gap: space.sm },
  body: { gap: space.md, paddingBottom: space.xl },
  center: { flex: 1, justifyContent: "center", gap: space.md },
  steps: { flexDirection: "row", alignItems: "center", gap: space.xs },
  stepDot: { width: 14, height: 14, borderRadius: 7, backgroundColor: colors.border },
  stepLine: { flex: 1, height: 4, borderRadius: 2, backgroundColor: colors.border },
  stepOn: { backgroundColor: colors.brand },
  place: { fontSize: 20, fontWeight: "600" },
  note: { backgroundColor: colors.surface, borderRadius: radius.sm, padding: space.sm },
  code: { fontSize: 44, fontWeight: "700", letterSpacing: 12 },
  cash: { backgroundColor: "#FFF4D6", borderRadius: radius.md, padding: space.md },
  cashText: { fontSize: 20, fontWeight: "600" },
  otp: {
    minHeight: touch + 8,
    borderWidth: 1.5,
    borderColor: colors.border,
    borderRadius: radius.md,
    fontSize: 32,
    textAlign: "center",
    letterSpacing: 16,
    color: colors.text,
  },
  otpError: { borderColor: colors.error },
});
