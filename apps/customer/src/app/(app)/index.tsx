import type { RestaurantSummary } from "@fd/api-client";
import { formatDistance, formatMoney, formatOpensAt } from "@fd/i18n";
import { useQuery } from "@tanstack/react-query";
import { router } from "expo-router";
import { useEffect, useState } from "react";
import { ActivityIndicator, FlatList, Pressable, RefreshControl, StyleSheet, TextInput, View } from "react-native";

import { CartBar, VegMark } from "@/components/food";
import { LanguagePicker } from "@/components/LanguagePicker";
import { Button, Screen, T } from "@/components/ui";
import { useI18n } from "@/lib/i18n";
import { labelOf, useDeliveryPlace } from "@/lib/addresses";
import { api } from "@/lib/session";
import { colors, fontFamily, fontSize, radius, space, touch } from "@/lib/theme";

function useDebounced<T>(value: T, ms: number): T {
  const [v, setV] = useState(value);
  useEffect(() => {
    const id = setTimeout(() => setV(value), ms);
    return () => clearTimeout(id);
  }, [value, ms]);
  return v;
}

/** Home: where you are, a search box, a veg toggle, and restaurants nearest first. */
export default function Home() {
  const { t, locale } = useI18n();
  const { place: spot, loading: locating } = useDeliveryPlace();
  const [query, setQuery] = useState("");
  const [vegOnly, setVegOnly] = useState(false);
  const q = useDebounced(query.trim(), 300);

  const restaurants = useQuery({
    queryKey: ["restaurants", spot.lat.toFixed(3), spot.lng.toFixed(3), q],
    queryFn: async () => {
      const { data, error } = await api.catalog.GET("/v1/restaurants", {
        params: { query: { lat: spot.lat, lng: spot.lng, ...(q ? { q } : {}) } },
      });
      if (error) throw new Error(error.error.message);
      return data;
    },
    enabled: !locating,
  });

  const zone = restaurants.data?.zone;
  // Open restaurants first; the server already sorts each group by distance.
  const list = (restaurants.data?.restaurants ?? [])
    .filter((r) => !vegOnly || r.is_pure_veg)
    .sort((a, b) => Number(isOpen(b)) - Number(isOpen(a)));

  return (
    <Screen>
      <View style={styles.header}>
        <Pressable
          style={styles.flex}
          accessibilityRole="button"
          accessibilityHint={t("address.pickHint")}
          onPress={() => router.push({ pathname: "/addresses", params: { pick: "1" } })}
        >
          <T variant="muted">
            {t("home.deliverTo")}
            {spot.kind === "saved" ? ` · ${labelOf(t, spot.address)}` : ""} ▾
          </T>
          <T numberOfLines={1} style={{ fontFamily: fontFamily(locale, "semibold") }}>
            {spot.label || "…"}
          </T>
        </Pressable>
        <Button kind="link" title={t("home.yourOrders")} onPress={() => router.push("/orders")} />
      </View>
      {!locating && spot.kind === "here" && !spot.fromDevice ? <T variant="muted">{t("home.locationDenied")}</T> : null}

      <TextInput
        value={query}
        onChangeText={setQuery}
        placeholder={t("home.search")}
        placeholderTextColor={colors.textMuted}
        accessibilityLabel={t("home.search")}
        returnKeyType="search"
        clearButtonMode="while-editing"
        maxLength={60}
        style={[styles.search, { fontFamily: fontFamily(locale) }]}
      />
      <View style={styles.filters}>
        <Pressable
          accessibilityRole="switch"
          accessibilityState={{ checked: vegOnly }}
          onPress={() => setVegOnly((v) => !v)}
          style={[styles.chip, vegOnly && styles.chipOn]}
        >
          <VegMark veg />
          <T style={vegOnly ? styles.chipTextOn : undefined}>{t("home.vegOnly")}</T>
        </Pressable>
        <View style={styles.flex} />
        <LanguagePicker />
      </View>

      {restaurants.isPending ? (
        <ActivityIndicator style={styles.loader} color={colors.brand} size="large" />
      ) : restaurants.isError ? (
        <View style={styles.center}>
          <T>{t("common.error")}</T>
          <Button kind="link" title={t("common.retry")} onPress={() => restaurants.refetch()} />
        </View>
      ) : zone?.status === "outside" ? (
        <View style={styles.center}>
          <T variant="title" style={styles.centerText}>{t("zone.outsideTitle")}</T>
          <T variant="muted" style={styles.centerText}>{t("zone.outsideBody")}</T>
          <Button kind="link" title={t("address.change")} onPress={() => router.push({ pathname: "/addresses", params: { pick: "1" } })} />
        </View>
      ) : (
        <FlatList
          data={list}
          keyExtractor={(r) => r.id}
          renderItem={({ item }) => <RestaurantCard r={item} />}
          ItemSeparatorComponent={() => <View style={styles.sep} />}
          ListHeaderComponent={
            <>
              {zone?.status === "paused" ? (
                <View style={styles.banner} accessibilityLiveRegion="polite">
                  <T style={{ fontFamily: fontFamily(locale, "semibold") }}>{t("zone.pausedTitle", { zone: zone.name ?? "" })}</T>
                  <T>{zone.reason ? t("zone.pausedBody", { reason: zone.reason }) : t("zone.pausedNoReason")}</T>
                </View>
              ) : null}
              {list.length ? <T variant="muted">{t("home.restaurantsNearby", { count: list.length })}</T> : null}
            </>
          }
          ListEmptyComponent={<T style={styles.empty}>{q ? t("home.searchEmpty", { query: q }) : t("home.empty")}</T>}
          refreshControl={<RefreshControl refreshing={restaurants.isRefetching} onRefresh={() => void restaurants.refetch()} />}
          contentContainerStyle={styles.listPad}
          keyboardShouldPersistTaps="handled"
          initialNumToRender={8}
          windowSize={7}
        />
      )}
      <CartBar />
    </Screen>
  );
}

function isOpen(r: RestaurantSummary): boolean {
  return r.is_accepting_orders && r.open_now;
}

function RestaurantCard({ r }: { r: RestaurantSummary }) {
  const { t, locale } = useI18n();
  const closed = !isOpen(r);
  return (
    <Pressable
      accessibilityRole="button"
      onPress={() => router.push({ pathname: "/restaurant/[id]", params: { id: r.id } })}
      style={({ pressed }) => [styles.card, pressed && styles.cardPressed, closed && styles.closed]}
    >
      <View style={styles.cardTop}>
        <T style={[styles.name, { fontFamily: fontFamily(locale, "semibold") }]} numberOfLines={1}>
          {r.name}
        </T>
        {r.rating > 0 ? (
          <View style={styles.rating}>
            <T style={styles.ratingText}>{r.rating.toFixed(1)} ★</T>
          </View>
        ) : null}
      </View>
      <T variant="muted" numberOfLines={1}>
        {r.cuisines.join(", ")} · {r.area}
      </T>
      <T variant="muted">
        {t("restaurant.deliveryTime", { minutes: r.eta_minutes })} ·{" "}
        {formatDistance(locale, r.distance_m)} · {t("restaurant.costForTwo", { amount: formatMoney(locale, r.avg_cost_for_two_paise) })}
      </T>
      {r.is_pure_veg ? (
        <View style={styles.inline}>
          <VegMark veg />
          <T variant="muted">{t("home.vegOnly")}</T>
        </View>
      ) : null}
      {closed ? (
        <T variant="error">
          {!r.open_now && r.opens_at ? `${t("open.closedNow")} · ${formatOpensAt(locale, r.opens_at)}` : t("restaurant.closed")}
        </T>
      ) : null}
    </Pressable>
  );
}

const styles = StyleSheet.create({
  flex: { flex: 1 },
  header: { flexDirection: "row", alignItems: "center", paddingTop: space.sm, gap: space.sm },
  search: {
    minHeight: touch,
    borderRadius: radius.md,
    backgroundColor: colors.surface,
    paddingHorizontal: space.md,
    fontSize: fontSize.md,
    color: colors.text,
    marginTop: space.sm,
  },
  filters: { flexDirection: "row", alignItems: "center", gap: space.sm, paddingVertical: space.sm },
  chip: {
    flexDirection: "row",
    alignItems: "center",
    gap: space.xs,
    minHeight: 40,
    paddingHorizontal: space.md,
    borderRadius: radius.lg,
    borderWidth: 1,
    borderColor: colors.border,
  },
  chipOn: { borderColor: colors.veg, backgroundColor: "#E8F5EC" },
  chipTextOn: { color: colors.veg },
  loader: { marginTop: space.xl },
  center: { alignItems: "center", marginTop: space.xl, gap: space.sm },
  empty: { textAlign: "center", marginTop: space.xl, color: colors.textMuted },
  listPad: { paddingBottom: 96, gap: space.sm },
  sep: { height: 1, backgroundColor: colors.border },
  card: { paddingVertical: space.md, gap: 2 },
  cardPressed: { backgroundColor: colors.surface },
  closed: { opacity: 0.6 },
  cardTop: { flexDirection: "row", alignItems: "center", gap: space.sm },
  name: { flex: 1, fontSize: fontSize.lg },
  rating: { backgroundColor: colors.veg, borderRadius: radius.sm, paddingHorizontal: 6, paddingVertical: 2 },
  ratingText: { color: "#fff", fontSize: 13 },
  inline: { flexDirection: "row", alignItems: "center", gap: space.xs },
  centerText: { textAlign: "center" },
  banner: { backgroundColor: "#FFF7E6", borderColor: "#F5C56B", borderWidth: 1, borderRadius: radius.md, padding: space.md, gap: space.xs, marginBottom: space.sm },
});
