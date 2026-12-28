import { formatMoney } from "@fd/i18n";
import { useQuery } from "@tanstack/react-query";
import { router } from "expo-router";
import { RefreshControl, ScrollView, StyleSheet, View } from "react-native";

import { Button, Card, Notice, Progress, Screen, T } from "@/components/ui";
import { useI18n } from "@/lib/i18n";
import { api } from "@/lib/session";
import { space } from "@/lib/theme";

/** Cash collected at doors: how much, the limit, how to hand it in, and past deposits. */
export default function CashScreen() {
  const { t, locale } = useI18n();
  const money = (p: number) => formatMoney(locale, p);
  const cash = useQuery({
    queryKey: ["cash"],
    queryFn: async () => {
      const { data, error } = await api.dispatch.GET("/v1/dispatch/rider/cash");
      if (error || !data) throw new Error("cash");
      return data;
    },
  });
  const c = cash.data;
  const when = (iso: string) => new Date(iso).toLocaleString(locale === "en" ? "en-IN" : `${locale}-IN`, { dateStyle: "medium", timeStyle: "short" });

  return (
    <Screen>
      <ScrollView contentContainerStyle={styles.body} refreshControl={<RefreshControl refreshing={cash.isRefetching} onRefresh={() => void cash.refetch()} />}>
        <Button kind="link" title={`‹ ${t("common.back")}`} onPress={() => (router.canGoBack() ? router.back() : router.replace("/"))} />
        <T variant="title" accessibilityRole="header">
          {t("rider.cash.title")}
        </T>
        <Card accent={c?.over_limit}>
          <T variant="muted">{t("rider.cash.holding")}</T>
          <T style={styles.big}>{c ? money(c.cash_paise) : "…"}</T>
          {c ? (
            <>
              <Progress value={c.cash_paise / c.cash_limit_paise} warn={c.over_limit} label={t("rider.cash.limit", { amount: money(c.cash_limit_paise) })} />
              <T variant="muted">{t("rider.cash.limit", { amount: money(c.cash_limit_paise) })}</T>
            </>
          ) : null}
        </Card>
        {c?.over_limit ? (
          <Notice>
            <T>{t("rider.cash.overLimit")}</T>
          </Notice>
        ) : null}
        <Card>
          <T variant="title">{t("rider.cash.howTitle")}</T>
          <T>1. {t("rider.cash.how1")}</T>
          <T>2. {t("rider.cash.how2")}</T>
          <T variant="muted">{t("rider.cash.howNote")}</T>
        </Card>
        <T variant="muted">{t("rider.cash.deposits")}</T>
        {c && c.deposits.length === 0 ? <T variant="muted">{t("rider.cash.noDeposits")}</T> : null}
        {c?.deposits.map((d) => (
          <View key={d.id} style={styles.row}>
            <View style={styles.flex}>
              <T>{d.method === "hub" ? t("rider.cash.atHub") : t("rider.cash.byUpi")}</T>
              <T variant="muted">
                {when(d.created_at)}
                {d.reference ? ` · ${d.reference}` : ""}
              </T>
            </View>
            <T style={styles.amount}>{money(d.amount_paise)}</T>
          </View>
        ))}
      </ScrollView>
    </Screen>
  );
}

const styles = StyleSheet.create({
  body: { gap: space.md, paddingBottom: space.xl },
  big: { fontSize: 32, fontWeight: "700" },
  row: { flexDirection: "row", alignItems: "center", gap: space.sm, paddingVertical: space.xs },
  flex: { flex: 1 },
  amount: { fontWeight: "600" },
});
