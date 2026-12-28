import type { WalletTxn } from "@fd/api-client";
import { formatMoney } from "@fd/i18n";
import { useInfiniteQuery } from "@tanstack/react-query";
import { router } from "expo-router";
import { ActivityIndicator, FlatList, RefreshControl, StyleSheet, View } from "react-native";

import { Button, Screen, T } from "@/components/ui";
import { useI18n } from "@/lib/i18n";
import { api } from "@/lib/session";
import { colors, fontFamily, radius, space } from "@/lib/theme";

/** Wallet balance and its history, 30 lines a page. Refunds taken to the wallet land here. */
export default function WalletScreen() {
  const { t, locale } = useI18n();
  const wallet = useInfiniteQuery({
    queryKey: ["wallet", "history"],
    initialPageParam: undefined as number | undefined,
    queryFn: async ({ pageParam }) => {
      const { data } = await api.orders.GET("/v1/wallet", { params: { query: pageParam ? { before: pageParam } : {} } });
      if (!data) throw new Error("could not load wallet");
      return data;
    },
    getNextPageParam: (last) => (last.txns.length === 30 ? last.txns[last.txns.length - 1]?.id : undefined),
  });
  const balance = wallet.data?.pages[0]?.balance_paise ?? 0;
  const txns: WalletTxn[] = wallet.data?.pages.flatMap((p) => p.txns) ?? [];
  const date = new Intl.DateTimeFormat(`${locale}-IN`, { day: "numeric", month: "short", hour: "numeric", minute: "2-digit" });
  const semibold = { fontFamily: fontFamily(locale, "semibold") };

  return (
    <Screen>
      <Button kind="link" title={`‹ ${t("common.back")}`} onPress={() => router.back()} />
      <T variant="title" accessibilityRole="header">
        {t("wallet.title")}
      </T>
      <View style={styles.balance} accessible accessibilityLabel={`${t("wallet.balance")} ${formatMoney(locale, balance)}`}>
        <T variant="muted">{t("wallet.balance")}</T>
        <T style={[styles.big, semibold]}>{formatMoney(locale, balance)}</T>
      </View>
      {wallet.isPending ? (
        <ActivityIndicator style={styles.loader} color={colors.brand} />
      ) : (
        <FlatList
          data={txns}
          keyExtractor={(x) => String(x.id)}
          refreshControl={<RefreshControl refreshing={wallet.isRefetching} onRefresh={() => void wallet.refetch()} />}
          ItemSeparatorComponent={() => <View style={styles.sep} />}
          ListEmptyComponent={<T variant="muted">{t("wallet.empty")}</T>}
          ListFooterComponent={
            wallet.hasNextPage ? (
              <Button kind="link" title={t("order.loadMore")} loading={wallet.isFetchingNextPage} onPress={() => void wallet.fetchNextPage()} />
            ) : undefined
          }
          renderItem={({ item: x }) => (
            <View style={styles.row}>
              <View style={styles.flex}>
                <T style={semibold}>{t(`wallet.kind.${x.kind}`)}</T>
                {x.note ? <T variant="muted">{x.note}</T> : null}
                <T variant="muted">{date.format(new Date(x.at))}</T>
              </View>
              <T style={[semibold, x.amount_paise > 0 ? styles.in : undefined]}>
                {x.amount_paise > 0 ? "+" : "−"}
                {formatMoney(locale, Math.abs(x.amount_paise))}
              </T>
            </View>
          )}
          contentContainerStyle={styles.pad}
        />
      )}
    </Screen>
  );
}

const styles = StyleSheet.create({
  flex: { flex: 1 },
  loader: { marginTop: 32 },
  balance: { backgroundColor: "#EAF6EE", borderRadius: radius.md, padding: space.md, gap: space.xs },
  big: { fontSize: 28 },
  row: { flexDirection: "row", alignItems: "center", gap: space.sm, paddingVertical: space.sm },
  in: { color: colors.success },
  sep: { height: 1, backgroundColor: colors.border },
  pad: { paddingBottom: space.lg },
});
