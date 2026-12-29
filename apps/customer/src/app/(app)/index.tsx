import type { Banner, HomeFeed } from "@fd/api-client";
import type { MessageKey } from "@fd/i18n";
import { useQuery } from "@tanstack/react-query";
import { router } from "expo-router";
import { useState } from "react";
import { ActivityIndicator, FlatList, Image, Modal, Pressable, RefreshControl, ScrollView, StyleSheet, View } from "react-native";

import { CartBar, VegMark } from "@/components/food";
import { LanguagePicker } from "@/components/LanguagePicker";
import { MiniCard, openRestaurant, RestaurantCard } from "@/components/RestaurantCard";
import { Button, Screen, T } from "@/components/ui";
import { labelOf } from "@fd/customer-core/addresses";
import { useDeliveryPlace } from "@/lib/addresses";
import { activeCount, bannerAction, cuisineLabel, filterQuery, type ListFilters, NO_FILTERS, SORTS } from "@fd/customer-core/discovery";
import { homeRow } from "@fd/customer-core/favourites";
import { useFavourites } from "@/lib/favourites";
import { zoneDelayText } from "@fd/customer-core/delays";
import { useI18n } from "@/lib/i18n";
import { hasOwnOffer } from "@fd/customer-core/offers";
import { useOfferBadges } from "@/lib/offers";
import { api } from "@/lib/session";
import { colors, fontFamily, fontSize, radius, space, touch } from "@/lib/theme";

/**
 * Home: where you are, a search box, then the feed (offers, cuisines,
 * collections) and every restaurant with filter chips. Open restaurants
 * always come first.
 */
export default function Home() {
  const { t, locale } = useI18n();
  const { place: spot, loading: locating } = useDeliveryPlace();
  const [filters, setFilters] = useState<ListFilters>(NO_FILTERS);
  const [sorting, setSorting] = useState(false);
  const at = [spot.lat.toFixed(3), spot.lng.toFixed(3)];
  const semibold = { fontFamily: fontFamily(locale, "semibold") };

  const feed = useQuery({
    queryKey: ["home", ...at],
    queryFn: async (): Promise<HomeFeed> => {
      const { data, error } = await api.catalog.GET("/v1/home", { params: { query: { lat: spot.lat, lng: spot.lng } } });
      if (error) throw new Error(error.error.message);
      return data;
    },
    enabled: !locating,
    staleTime: 60_000,
  });

  const list = useQuery({
    queryKey: ["restaurants", ...at, filterQuery(filters)],
    queryFn: async () => {
      const { data, error } = await api.catalog.GET("/v1/restaurants", {
        params: { query: { lat: spot.lat, lng: spot.lng, ...filterQuery(filters) } },
      });
      if (error) throw new Error(error.error.message);
      return data;
    },
    enabled: !locating,
    placeholderData: (prev) => prev, // keep the old list while a filter changes
  });

  const badges = useOfferBadges();
  const saved = homeRow(useFavourites().data);
  const zone = list.data?.zone ?? feed.data?.zone;
  // The server's filters run there; "Offers" is checked here against the offer list.
  const shown = filters.offers ? (list.data?.restaurants ?? []).filter((r) => hasOwnOffer(badges.data, r.id)) : (list.data?.restaurants ?? []);
  const filtering = activeCount(filters) > 0;
  const set = (patch: Partial<ListFilters>) => setFilters((f) => ({ ...f, ...patch }));

  function tapBanner(b: Banner) {
    const a = bannerAction(b);
    if (a.kind === "restaurant") openRestaurant(a.id);
    else if (a.kind === "search") router.push({ pathname: "/search", params: { q: a.q } });
    else setFilters(a.filters);
  }

  const header = (
    <>
      {zone?.status === "paused" ? (
        <View style={styles.notice} accessibilityLiveRegion="polite">
          <T style={semibold}>{t("zone.pausedTitle", { zone: zone.name ?? "" })}</T>
          <T>{zone.reason ? t("zone.pausedBody", { reason: zone.reason }) : t("zone.pausedNoReason")}</T>
        </View>
      ) : zoneDelayText(t, zone) ? (
        <View style={styles.notice} accessibilityLiveRegion="polite">
          <T>{zoneDelayText(t, zone)}</T>
        </View>
      ) : null}

      {!filtering && feed.data ? (
        <>
          {feed.data.banners.length ? (
            <FlatList
              horizontal
              data={feed.data.banners}
              keyExtractor={(b) => b.id}
              showsHorizontalScrollIndicator={false}
              contentContainerStyle={styles.row}
              renderItem={({ item: b }) => (
                <Pressable accessibilityRole="button" accessibilityLabel={`${b.title}. ${b.subtitle}`} onPress={() => tapBanner(b)} style={styles.banner}>
                  {b.image_url ? <Image source={{ uri: b.image_url }} style={StyleSheet.absoluteFill} resizeMode="cover" /> : null}
                  <View style={[styles.bannerText, b.image_url ? styles.bannerShade : null]}>
                    <T style={[styles.bannerTitle, semibold]} numberOfLines={2}>
                      {b.title}
                    </T>
                    {b.subtitle ? (
                      <T style={styles.bannerSub} numberOfLines={2}>
                        {b.subtitle}
                      </T>
                    ) : null}
                  </View>
                </Pressable>
              )}
            />
          ) : null}

          {feed.data.cuisines.length ? (
            <>
              <T style={[styles.heading, semibold]}>{t("home.whatsOnYourMind")}</T>
              <ScrollView horizontal showsHorizontalScrollIndicator={false} contentContainerStyle={styles.row}>
                {feed.data.cuisines.map((c) => (
                  <Chip key={c.name} label={cuisineLabel(t, c.name)} onPress={() => set({ cuisine: c.name })} />
                ))}
              </ScrollView>
            </>
          ) : null}

          {saved.length ? (
            <View>
              <View style={styles.rowHead}>
                <T style={[styles.heading, semibold]}>{t("fav.row")}</T>
                <Button kind="link" title={t("home.seeAll")} onPress={() => router.push("/favourites")} />
              </View>
              <FlatList
                horizontal
                data={saved}
                keyExtractor={(r) => r.id}
                renderItem={({ item }) => <MiniCard r={item} />}
                showsHorizontalScrollIndicator={false}
                contentContainerStyle={styles.row}
              />
            </View>
          ) : null}

          {feed.data.collections.map((c) => (
            <View key={c.key}>
              <View style={styles.rowHead}>
                <T style={[styles.heading, semibold]}>{t(`collection.${c.key}` as MessageKey)}</T>
                <Button kind="link" title={t("home.seeAll")} onPress={() => set({ collection: c.key })} />
              </View>
              <FlatList
                horizontal
                data={c.restaurants}
                keyExtractor={(r) => r.id}
                renderItem={({ item }) => <MiniCard r={item} />}
                showsHorizontalScrollIndicator={false}
                contentContainerStyle={styles.row}
              />
            </View>
          ))}
        </>
      ) : null}

      <T style={[styles.heading, semibold]} accessibilityRole="header">
        {filters.collection ? t(`collection.${filters.collection}` as MessageKey) : t("home.allRestaurants")}
        {list.data ? ` (${list.data.total})` : ""}
      </T>
      <ScrollView horizontal showsHorizontalScrollIndicator={false} contentContainerStyle={styles.row} keyboardShouldPersistTaps="handled">
        <Chip label={`${t("filter.sort")}: ${t(`sort.${filters.sort}` as MessageKey)} ▾`} on={filters.sort !== "relevance"} onPress={() => setSorting(true)} />
        {filters.collection ? <Chip label={`${t(`collection.${filters.collection}` as MessageKey)} ✕`} on onPress={() => set({ collection: undefined })} /> : null}
        {filters.cuisine ? <Chip label={`${cuisineLabel(t, filters.cuisine)} ✕`} on onPress={() => set({ cuisine: undefined })} /> : null}
        <Chip label={t("filter.rating4")} on={filters.rating4} onPress={() => set({ rating4: !filters.rating4 })} />
        <Chip label={t("filter.fast")} on={filters.fast} onPress={() => set({ fast: !filters.fast })} />
        <Chip label={t("home.vegOnly")} on={filters.veg} veg onPress={() => set({ veg: !filters.veg })} />
        <Chip label={t("filter.budget")} on={filters.budget} onPress={() => set({ budget: !filters.budget })} />
        {badges.data && Object.keys(badges.data.by_restaurant).length ? (
          <Chip label={`🏷 ${t("offer.filter")}`} on={filters.offers} onPress={() => set({ offers: !filters.offers })} />
        ) : null}
        {filtering ? <Chip label={t("filter.clear", { count: activeCount(filters) })} onPress={() => setFilters(NO_FILTERS)} /> : null}
      </ScrollView>
    </>
  );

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
          <T numberOfLines={1} style={semibold}>
            {spot.label || "…"}
          </T>
        </Pressable>
        <LanguagePicker />
        <Button kind="link" title={t("home.yourOrders")} onPress={() => router.push("/orders")} />
      </View>
      {!locating && spot.kind === "here" && !spot.fromDevice ? <T variant="muted">{t("home.locationDenied")}</T> : null}

      <Pressable accessibilityRole="search" onPress={() => router.push("/search")} style={styles.search}>
        <T variant="muted">🔍 {t("search.placeholder")}</T>
      </Pressable>

      {list.isPending ? (
        <ActivityIndicator style={styles.loader} color={colors.brand} size="large" />
      ) : list.isError ? (
        <View style={styles.center}>
          <T>{t("common.error")}</T>
          <Button kind="link" title={t("common.retry")} onPress={() => list.refetch()} />
        </View>
      ) : zone?.status === "outside" ? (
        <View style={styles.center}>
          <T variant="title" style={styles.centerText}>
            {t("zone.outsideTitle")}
          </T>
          <T variant="muted" style={styles.centerText}>
            {t("zone.outsideBody")}
          </T>
          <Button kind="link" title={t("address.change")} onPress={() => router.push({ pathname: "/addresses", params: { pick: "1" } })} />
        </View>
      ) : (
        <FlatList
          data={shown}
          keyExtractor={(r) => r.id}
          renderItem={({ item }) => <RestaurantCard r={item} />}
          ItemSeparatorComponent={() => <View style={styles.sep} />}
          ListHeaderComponent={header}
          ListEmptyComponent={
            <View style={styles.center}>
              <T style={styles.centerText}>{filtering ? t("filter.none") : t("home.empty")}</T>
              {filtering ? <Button kind="link" title={t("filter.clear", { count: activeCount(filters) })} onPress={() => setFilters(NO_FILTERS)} /> : null}
            </View>
          }
          refreshControl={
            <RefreshControl
              refreshing={list.isRefetching && !list.isPlaceholderData}
              onRefresh={() => {
                void list.refetch();
                void feed.refetch();
                void badges.refetch();
              }}
            />
          }
          contentContainerStyle={styles.listPad}
          initialNumToRender={8}
          windowSize={7}
        />
      )}

      <Modal visible={sorting} transparent animationType="fade" onRequestClose={() => setSorting(false)}>
        <Pressable style={styles.scrim} onPress={() => setSorting(false)} accessibilityLabel={t("common.close")} />
        <View style={styles.sheet}>
          <T style={[styles.heading, semibold]}>{t("filter.sortBy")}</T>
          {SORTS.map((s) => (
            <Pressable
              key={s}
              accessibilityRole="radio"
              accessibilityState={{ checked: filters.sort === s }}
              style={styles.sortRow}
              onPress={() => {
                set({ sort: s });
                setSorting(false);
              }}
            >
              <T style={filters.sort === s ? semibold : undefined}>{t(`sort.${s}` as MessageKey)}</T>
              <T>{filters.sort === s ? "●" : "○"}</T>
            </Pressable>
          ))}
        </View>
      </Modal>
      <CartBar />
    </Screen>
  );
}

function Chip({ label, on, veg, onPress }: { label: string; on?: boolean; veg?: boolean; onPress: () => void }) {
  return (
    <Pressable accessibilityRole="button" accessibilityState={{ selected: !!on }} onPress={onPress} style={[styles.chip, on && styles.chipOn]}>
      {veg ? <VegMark veg /> : null}
      <T style={on ? styles.chipTextOn : undefined}>{label}</T>
    </Pressable>
  );
}

const styles = StyleSheet.create({
  flex: { flex: 1 },
  header: { flexDirection: "row", alignItems: "center", paddingTop: space.sm, gap: space.sm },
  search: { minHeight: touch, borderRadius: radius.md, backgroundColor: colors.surface, paddingHorizontal: space.md, justifyContent: "center", marginVertical: space.sm },
  row: { gap: space.sm, paddingVertical: space.xs },
  rowHead: { flexDirection: "row", alignItems: "center", justifyContent: "space-between" },
  heading: { fontSize: fontSize.lg, marginTop: space.md, marginBottom: space.xs },
  banner: { width: 300, height: 140, borderRadius: radius.lg, overflow: "hidden", backgroundColor: colors.brand, justifyContent: "flex-end" },
  bannerText: { padding: space.md, gap: 2 },
  bannerShade: { backgroundColor: "rgba(0,0,0,0.38)" },
  bannerTitle: { color: "#fff", fontSize: fontSize.lg },
  bannerSub: { color: "#fff" },
  chip: { flexDirection: "row", alignItems: "center", gap: space.xs, minHeight: 40, paddingHorizontal: space.md, borderRadius: radius.lg, borderWidth: 1, borderColor: colors.border },
  chipOn: { borderColor: colors.brand, backgroundColor: "#FDECEE" },
  chipTextOn: { color: colors.brandDark },
  loader: { marginTop: space.xl },
  center: { alignItems: "center", marginTop: space.xl, gap: space.sm },
  centerText: { textAlign: "center" },
  listPad: { paddingBottom: 96 },
  sep: { height: 1, backgroundColor: colors.border },
  notice: { backgroundColor: "#FFF7E6", borderColor: "#F5C56B", borderWidth: 1, borderRadius: radius.md, padding: space.md, gap: space.xs, marginBottom: space.sm },
  scrim: { flex: 1, backgroundColor: "rgba(0,0,0,0.4)" },
  sheet: { backgroundColor: colors.background, padding: space.md, borderTopLeftRadius: radius.lg, borderTopRightRadius: radius.lg, paddingBottom: space.xl },
  sortRow: { flexDirection: "row", justifyContent: "space-between", alignItems: "center", minHeight: touch },
});
