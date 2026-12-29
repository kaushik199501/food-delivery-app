import { useInfiniteQuery } from "@tanstack/react-query";
import { router, useLocalSearchParams } from "expo-router";
import { ActivityIndicator, FlatList, StyleSheet, View } from "react-native";

import { starColor } from "@/components/Stars";
import { Button, Screen, T } from "@/components/ui";
import { useI18n } from "@/lib/i18n";
import { tagKey } from "@fd/customer-core/rating";
import { api } from "@/lib/session";
import { colors, fontFamily, radius, space } from "@/lib/theme";

const PAGE = 20;

/** A restaurant's rating and what customers wrote, newest first. */
export default function ReviewsScreen() {
  const { id = "", name = "" } = useLocalSearchParams<{ id: string; name?: string }>();
  const { t, locale } = useI18n();
  const reviews = useInfiniteQuery({
    queryKey: ["reviews", id],
    initialPageParam: 0,
    queryFn: async ({ pageParam }) => {
      const { data, error } = await api.orders.GET("/v1/restaurants/{restaurantID}/reviews", {
        params: { path: { restaurantID: id }, query: { limit: PAGE, offset: pageParam } },
      });
      if (!data) throw new Error(error ? "error" : "error");
      return data;
    },
    getNextPageParam: (last, all) => (last.has_more ? all.length * PAGE : undefined),
  });
  const first = reviews.data?.pages[0];
  const items = reviews.data?.pages.flatMap((p) => p.reviews) ?? [];
  const day = new Intl.DateTimeFormat(`${locale}-IN`, { day: "numeric", month: "short", year: "numeric" });
  const semibold = { fontFamily: fontFamily(locale, "semibold") };

  return (
    <Screen>
      <FlatList
        data={items}
        keyExtractor={(r, i) => `${r.at}-${i}`}
        contentContainerStyle={styles.body}
        onEndReached={() => reviews.hasNextPage && !reviews.isFetchingNextPage && void reviews.fetchNextPage()}
        ListHeaderComponent={
          <View style={styles.head}>
            <Button kind="link" title={`‹ ${t("common.back")}`} onPress={() => router.back()} />
            <T variant="title" accessibilityRole="header">
              {name ? t("reviews.titleFor", { name }) : t("reviews.title")}
            </T>
            {reviews.isLoading ? <ActivityIndicator /> : null}
            {first && first.summary.rating_count > 0 ? (
              <View style={styles.summary}>
                <View style={styles.big}>
                  <T style={[styles.bigNumber, semibold]}>{first.summary.rating.toFixed(1)} ★</T>
                  <T variant="muted">{t("reviews.count", { count: first.summary.rating_count })}</T>
                </View>
                <View style={styles.bars}>
                  {[5, 4, 3, 2, 1].map((n) => {
                    const c = first.summary.stars[n - 1] ?? 0;
                    const w = first.summary.rating_count ? c / first.summary.rating_count : 0;
                    return (
                      <View key={n} style={styles.barRow} accessible accessibilityLabel={t("reviews.bar", { stars: n, count: c })}>
                        <T variant="muted" style={styles.barLabel}>
                          {n}★
                        </T>
                        <View style={styles.barTrack}>
                          <View style={[styles.barFill, { width: `${Math.round(w * 100)}%`, backgroundColor: starColor(n) }]} />
                        </View>
                      </View>
                    );
                  })}
                </View>
              </View>
            ) : first ? (
              <T variant="muted">{t("reviews.none")}</T>
            ) : null}
          </View>
        }
        renderItem={({ item: r }) => (
          <View style={styles.card}>
            <View style={styles.cardHead}>
              <View style={[styles.badge, { backgroundColor: starColor(r.food_stars) }]}>
                <T style={styles.badgeText}>{r.food_stars} ★</T>
              </View>
              <T variant="muted">{day.format(new Date(r.at))}</T>
            </View>
            {r.food_tags.length ? <T variant="muted">{r.food_tags.map((x) => t(tagKey(x))).join(" · ")}</T> : null}
            <T>{r.review}</T>
            {r.reply ? (
              <View style={styles.reply}>
                <T style={semibold}>{t("reviews.restaurantReplied")}</T>
                <T>{r.reply}</T>
              </View>
            ) : null}
          </View>
        )}
        ListFooterComponent={reviews.isFetchingNextPage ? <ActivityIndicator /> : undefined}
      />
    </Screen>
  );
}

const styles = StyleSheet.create({
  body: { padding: space.md, gap: space.md },
  head: { gap: space.sm },
  summary: { flexDirection: "row", gap: space.lg, alignItems: "center", paddingVertical: space.sm },
  big: { alignItems: "center" },
  bigNumber: { fontSize: 32 },
  bars: { flex: 1, gap: 4 },
  barRow: { flexDirection: "row", alignItems: "center", gap: space.sm },
  barLabel: { width: 28 },
  barTrack: { flex: 1, height: 8, borderRadius: 4, backgroundColor: colors.surface, overflow: "hidden" },
  barFill: { height: 8 },
  card: { borderWidth: 1, borderColor: colors.border, borderRadius: radius.md, padding: space.md, gap: space.xs },
  cardHead: { flexDirection: "row", justifyContent: "space-between", alignItems: "center" },
  badge: { borderRadius: radius.sm, paddingHorizontal: 8, paddingVertical: 2 },
  badgeText: { color: "#fff" },
  reply: { backgroundColor: colors.surface, borderRadius: radius.sm, padding: space.sm, gap: 2, marginTop: space.xs },
});
