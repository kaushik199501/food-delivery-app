import { formatDistance, formatMoney } from "@fd/i18n";
import { useQuery } from "@tanstack/react-query";
import { router } from "expo-router";
import { useState } from "react";
import { FlatList, StyleSheet, View } from "react-native";

import { Button, Card, Screen, T } from "@/components/ui";
import { useI18n } from "@/lib/i18n";
import { api } from "@/lib/session";
import { colors, space } from "@/lib/theme";

/** What the rider has earned, what cash they hold, and their recent trips. */
export default function Earnings() {
  const { t, locale } = useI18n();
  const money = (p: number) => formatMoney(locale, p);

  const balance = useQuery({
    queryKey: ["earnings"],
    queryFn: async () => {
      const { data, error } = await api.ledger.GET("/v1/ledger/rider");
      if (error || !data) throw new Error("ledger");
      return data;
    },
  });
  const weeks = useQuery({
    queryKey: ["weeks"],
    queryFn: async () => {
      const { data, error } = await api.dispatch.GET("/v1/dispatch/rider/weeks");
      if (error || !data) throw new Error("weeks");
      return data.weeks;
    },
  });
  const [week, setWeek] = useState(0);
  const w = weeks.data?.[week];
  const weekLabel = (monday: string) => {
    const d = new Date(`${monday}T00:00:00`);
    const end = new Date(d.getTime() + 6 * 86_400_000);
    const f = (x: Date) => x.toLocaleDateString(locale === "en" ? "en-IN" : `${locale}-IN`, { day: "numeric", month: "short" });
    return `${f(d)} – ${f(end)}`;
  };
  const trips = useQuery({
    queryKey: ["trips"],
    queryFn: async () => {
      const { data, error } = await api.dispatch.GET("/v1/dispatch/rider/trips");
      if (error || !data) throw new Error("trips");
      return data.trips;
    },
  });

  // Their rating from customers and tips added after delivery (#28).
  const rating = useQuery({
    queryKey: ["rider-rating"],
    queryFn: async () => (await api.orders.GET("/v1/rider/rating")).data ?? null,
    staleTime: 5 * 60_000,
  });
  const r = rating.data;

  const b = balance.data;
  return (
    <Screen>
      <FlatList
        data={trips.data ?? []}
        keyExtractor={(tr) => tr.order_id}
        contentContainerStyle={styles.body}
        ListHeaderComponent={
          <View style={styles.body}>
            <Button kind="link" title={`‹ ${t("common.back")}`} onPress={() => (router.canGoBack() ? router.back() : router.replace("/"))} />
            <T variant="title" accessibilityRole="header">
              {t("rider.earnings.title")}
            </T>
            <Card>
              <View style={styles.line}>
                <T>{t("rider.earnings.earned")}</T>
                <T style={styles.amount}>{b ? money(b.earned_paise) : "…"}</T>
              </View>
              <View style={styles.line}>
                <T>{t("rider.earnings.cash")}</T>
                <T style={styles.amount}>{b ? money(b.cash_in_hand_paise) : "…"}</T>
              </View>
              {b && b.advance_paise > 0 ? <Row label={t("rider.pay.advanceLeft")} value={`− ${money(b.advance_paise)}`} /> : null}
              <View style={[styles.line, styles.total]}>
                <T style={styles.amount}>{b && b.net_paise < 0 ? t("rider.earnings.youDeposit") : t("rider.earnings.wePay")}</T>
                <T style={styles.amount}>{b ? money(Math.abs(b.net_paise)) : "…"}</T>
              </View>
              <Button kind="outline" title={t("rider.pay.open")} onPress={() => router.push("/pay")} />
            </Card>
            {r ? (
              <Card>
                <View style={styles.line}>
                  <T>{t("rider.rating.title")}</T>
                  <T style={styles.amount}>
                    {r.rating_count >= r.show_rating_min ? `${r.rating.toFixed(1)} ★` : t("rider.rating.new")}
                  </T>
                </View>
                <T variant="muted">
                  {r.rating_count >= r.show_rating_min
                    ? t("rider.rating.from", { count: r.rating_count })
                    : t("rider.rating.needMore", { count: r.show_rating_min - r.rating_count })}
                </T>
                {r.tips_count_30d > 0 ? (
                  <View style={styles.line}>
                    <T>{t("rider.rating.tips", { count: r.tips_count_30d })}</T>
                    <T style={styles.amount}>{money(r.tips_paise_30d)}</T>
                  </View>
                ) : null}
              </Card>
            ) : null}
            {w ? (
              <Card>
                <View style={styles.line}>
                  <Button kind="link" title="‹" accessibilityLabel={t("rider.week.older")} disabled={week >= (weeks.data?.length ?? 1) - 1} onPress={() => setWeek(week + 1)} />
                  <T style={styles.amount}>{week === 0 ? t("rider.week.this") : weekLabel(w.week)}</T>
                  <Button kind="link" title="›" accessibilityLabel={t("rider.week.newer")} disabled={week === 0} onPress={() => setWeek(week - 1)} />
                </View>
                <Row label={t("rider.week.trips", { count: w.trips })} value={money(w.trip_pay_paise)} />
                <Row label={t("rider.week.tips")} value={money(w.tips_paise)} />
                <Row label={t("rider.week.bonus")} value={money(w.bonus_paise)} />
                <Row label={t("rider.week.earned")} value={money(w.earned_paise)} strong />
                <Row label={t("rider.week.cash")} value={`− ${money(w.cash_paise)}`} />
                <Row label={t("rider.week.deposits")} value={`+ ${money(w.deposit_paise)}`} />
                <Row label={w.net_paise < 0 ? t("rider.earnings.youDeposit") : t("rider.earnings.wePay")} value={money(Math.abs(w.net_paise))} strong />
                <T variant="muted">{t("rider.week.note")}</T>
              </Card>
            ) : null}
            <Button kind="link" title={t("rider.cash.open")} onPress={() => router.push("/cash")} />
            <T variant="muted">{t("rider.earnings.trips")}</T>
          </View>
        }
        ListEmptyComponent={<T variant="muted">{trips.isLoading ? t("common.wait") : t("rider.earnings.noTrips")}</T>}
        renderItem={({ item }) => (
          <View style={styles.trip}>
            <View style={styles.flex}>
              <T>{item.order_code}</T>
              <T variant="muted">
                {formatDistance(locale, item.trip_m)}
                {item.finished_at ? ` · ${new Date(item.finished_at).toLocaleDateString(locale === "en" ? "en-IN" : `${locale}-IN`, { day: "numeric", month: "short" })}` : ""}
              </T>
            </View>
            <View style={styles.right}>
              <T style={styles.amount}>
                {item.status === "delivered" || item.status === "undeliverable"
                  ? money(item.payout_paise)
                  : item.status === "cancelled"
                    ? t("rider.earnings.cancelled")
                    : t("rider.earnings.inProgress")}
              </T>
              {item.tip_paise ? <T variant="muted">{t("rider.earnings.tip", { amount: money(item.tip_paise) })}</T> : null}
              {item.shared ? <T variant="muted">{t("rider.earnings.shared")}</T> : null}
              {item.status === "undeliverable" ? <T variant="muted">{t("rider.earnings.undeliverable")}</T> : null}
            </View>
          </View>
        )}
      />
    </Screen>
  );
}

function Row({ label, value, strong }: { label: string; value: string; strong?: boolean }) {
  return (
    <View style={styles.line}>
      <T style={strong ? styles.amount : undefined}>{label}</T>
      <T style={strong ? styles.amount : undefined}>{value}</T>
    </View>
  );
}

const styles = StyleSheet.create({
  right: { alignItems: "flex-end" },
  body: { gap: space.md, paddingBottom: space.md },
  flex: { flex: 1 },
  line: { flexDirection: "row", justifyContent: "space-between", alignItems: "center" },
  total: { borderTopWidth: 1, borderTopColor: colors.border, paddingTop: space.sm },
  amount: { fontWeight: "600" },
  trip: { flexDirection: "row", alignItems: "center", paddingVertical: space.sm, borderBottomWidth: 1, borderBottomColor: colors.border },
});
