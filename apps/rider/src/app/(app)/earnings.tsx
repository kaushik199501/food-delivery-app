import { formatDistance, formatMoney } from "@fd/i18n";
import { useQuery } from "@tanstack/react-query";
import { router } from "expo-router";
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
  const trips = useQuery({
    queryKey: ["trips"],
    queryFn: async () => {
      const { data, error } = await api.dispatch.GET("/v1/dispatch/rider/trips");
      if (error || !data) throw new Error("trips");
      return data.trips;
    },
  });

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
              <View style={[styles.line, styles.total]}>
                <T style={styles.amount}>{b && b.net_paise < 0 ? t("rider.earnings.youDeposit") : t("rider.earnings.wePay")}</T>
                <T style={styles.amount}>{b ? money(Math.abs(b.net_paise)) : "…"}</T>
              </View>
            </Card>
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
            <T style={styles.amount}>{item.status === "delivered"
                ? money(item.payout_paise)
                : item.status === "cancelled"
                  ? t("rider.earnings.cancelled")
                  : t("rider.earnings.inProgress")}</T>
          </View>
        )}
      />
    </Screen>
  );
}

const styles = StyleSheet.create({
  body: { gap: space.md, paddingBottom: space.md },
  flex: { flex: 1 },
  line: { flexDirection: "row", justifyContent: "space-between", alignItems: "center" },
  total: { borderTopWidth: 1, borderTopColor: colors.border, paddingTop: space.sm },
  amount: { fontWeight: "600" },
  trip: { flexDirection: "row", alignItems: "center", paddingVertical: space.sm, borderBottomWidth: 1, borderBottomColor: colors.border },
});
