import { slotText, statusKey } from "@fd/customer-core/orderKinds";
import { formatMoney } from "@fd/i18n";
import { useInfiniteQuery, useQuery } from "@tanstack/react-query";
import { router } from "expo-router";
import { ActivityIndicator, FlatList, Pressable, RefreshControl, StyleSheet, View } from "react-native";

import { Button, Screen, T } from "@/components/ui";
import { useI18n } from "@/lib/i18n";
import { signOut } from "@/lib/push";
import { api } from "@/lib/session";
import { colors, fontFamily, space } from "@/lib/theme";

/** Order history, newest first. Also home to "Log out", out of the way of ordering. */
export default function OrdersScreen() {
  const { t, locale } = useI18n();
  // 20 orders a page, older pages on demand ("before" = placed_at of the last one shown).
  const orders = useInfiniteQuery({
    queryKey: ["orders"],
    initialPageParam: undefined as string | undefined,
    queryFn: async ({ pageParam }) => {
      const { data } = await api.orders.GET("/v1/orders", { params: { query: pageParam ? { before: pageParam } : {} } });
      if (!data) throw new Error("could not load orders");
      return data.orders;
    },
    getNextPageParam: (last) => (last.length === 20 ? last[last.length - 1]?.placed_at : undefined),
  });
  const list = orders.data?.pages.flat() ?? [];
  const wallet = useQuery({
    queryKey: ["wallet"],
    queryFn: async () => (await api.orders.GET("/v1/wallet", {})).data ?? null,
  });
  const date = new Intl.DateTimeFormat(`${locale}-IN`, { day: "numeric", month: "short", hour: "numeric", minute: "2-digit" });

  return (
    <Screen>
      <Button kind="link" title={`‹ ${t("common.back")}`} onPress={() => router.back()} />
      <T variant="title" accessibilityRole="header">
        {t("home.yourOrders")}
      </T>
      <Button kind="link" title={t("group.haveLink")} onPress={() => router.push("/group/join")} />
      {orders.isPending ? (
        <ActivityIndicator style={styles.loader} color={colors.brand} />
      ) : (
        <FlatList
          data={list}
          refreshControl={<RefreshControl refreshing={orders.isRefetching} onRefresh={() => void orders.refetch()} />}
          ListFooterComponent={
            orders.hasNextPage ? (
              <Button kind="link" title={t("order.loadMore")} loading={orders.isFetchingNextPage} onPress={() => void orders.fetchNextPage()} />
            ) : undefined
          }
          keyExtractor={(o) => o.id}
          ItemSeparatorComponent={() => <View style={styles.sep} />}
          ListEmptyComponent={<T variant="muted">{t("order.empty")}</T>}
          renderItem={({ item: o }) => (
            <Pressable
              accessibilityRole="button"
              onPress={() => router.push({ pathname: "/order/[id]", params: { id: o.id } })}
              style={styles.row}
            >
              <T style={{ fontFamily: fontFamily(locale, "semibold") }}>{o.restaurant_name}</T>
              <T variant="muted" numberOfLines={1}>
                {o.items.map((i) => `${i.quantity} × ${i.name}${i.options ? ` (${i.options})` : ""}`).join(", ")}
              </T>
              <T variant="muted">
                {t(statusKey(o.status, o.fulfilment))} · {formatMoney(locale, o.bill.total_paise)} ·{" "}
                {o.status === "scheduled" && o.scheduled_for ? slotText(t, locale, o.scheduled_for) : date.format(new Date(o.placed_at))}
              </T>
            </Pressable>
          )}
          contentContainerStyle={styles.pad}
        />
      )}
      <Button
        kind="link"
        title={wallet.data ? t("wallet.open", { amount: formatMoney(locale, wallet.data.balance_paise) }) : t("wallet.title")}
        onPress={() => router.push("/wallet")}
      />
      <View style={styles.links}>
        <Button kind="link" title={t("party.title")} onPress={() => router.push("/party")} />
        <Button kind="link" title={t("member.title")} onPress={() => router.push("/membership")} />
        <Button kind="link" title={t("invite.title")} onPress={() => router.push("/invite")} />
        <Button kind="link" title={t("giftcard.title")} onPress={() => router.push("/gift-cards")} />
        <Button kind="link" title={t("fav.title")} onPress={() => router.push("/favourites")} />
        <Button kind="link" title={t("help.open")} onPress={() => router.push({ pathname: "/chat", params: { thread: "support:me" } })} />
        <Button kind="link" title={t("notify.title")} onPress={() => router.push("/notifications")} />
        <Button kind="link" title={t("privacy.title")} onPress={() => router.push("/privacy")} />
      </View>
      <Button kind="link" title={t("auth.logout")} onPress={() => void signOut()} />
    </Screen>
  );
}

const styles = StyleSheet.create({
  loader: { marginTop: space.xl },
  sep: { height: 1, backgroundColor: colors.border },
  row: { paddingVertical: space.md, gap: 2 },
  pad: { paddingVertical: space.md },
  links: { flexDirection: "row", flexWrap: "wrap", columnGap: space.lg },
});
