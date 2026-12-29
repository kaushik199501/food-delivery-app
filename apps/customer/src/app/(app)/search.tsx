import type { DietFilter, SearchResult } from "@fd/api-client";
import { formatMoney } from "@fd/i18n";
import { useQuery } from "@tanstack/react-query";
import { router, useLocalSearchParams } from "expo-router";
import { useEffect, useState } from "react";
import { ActivityIndicator, Image, Pressable, ScrollView, StyleSheet, TextInput, View } from "react-native";

import { DietChips } from "@/components/DietChips";
import { CartBar, VegMark } from "@/components/food";
import { AdCard, ClosedNote, isOpen, openRestaurant, RestaurantCard } from "@/components/RestaurantCard";
import { Button, Screen, T } from "@/components/ui";
import { useDeliveryPlace } from "@/lib/addresses";
import { dietFacts, dietParam } from "@fd/customer-core/diet";
import { addRecent } from "@fd/customer-core/discovery";
import { loadRecent, saveRecent } from "@/lib/recentSearches";
import { useI18n } from "@/lib/i18n";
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

/**
 * Search dishes and restaurants as you type. Before typing, your recent
 * searches (kept only on this phone). Tapping a dish opens its restaurant
 * at that dish.
 */
export default function SearchScreen() {
  const params = useLocalSearchParams<{ q?: string }>();
  const { t, locale } = useI18n();
  const { place } = useDeliveryPlace();
  const [text, setText] = useState(params.q ?? "");
  const [diets, setDiets] = useState<DietFilter[]>([]);
  const diet = dietParam(diets);
  const [recent, setRecent] = useState<string[]>([]);
  const q = useDebounced(text.trim(), 300);
  const semibold = { fontFamily: fontFamily(locale, "semibold") };

  useEffect(() => {
    void loadRecent().then(setRecent);
  }, []);

  const remember = (s: string) => {
    const next = addRecent(recent, s);
    setRecent(next);
    void saveRecent(next);
  };
  const forget = (s: string | null) => {
    const next = s === null ? [] : recent.filter((x) => x !== s);
    setRecent(next);
    void saveRecent(next);
  };

  // With a diet chosen, nothing needs to be typed: it lists what fits nearby.
  const active = q.length >= 2 || (!q && diet !== "");
  const res = useQuery({
    queryKey: ["search", place.lat.toFixed(3), place.lng.toFixed(3), q.toLowerCase(), diet],
    queryFn: async (): Promise<SearchResult> => {
      const { data, error } = await api.catalog.GET("/v1/search", { params: { query: { lat: place.lat, lng: place.lng, ...(q ? { q } : {}), ...(diet ? { diet } : {}) } } });
      if (error) throw new Error(error.error.message);
      return data;
    },
    enabled: active,
    staleTime: 60_000,
    placeholderData: (prev) => prev,
  });

  const data = active ? res.data : undefined;
  const nothing = data && data.restaurants.length === 0 && data.dishes.length === 0;

  return (
    <Screen>
      <View style={styles.top}>
        <Button kind="link" title="‹" accessibilityLabel={t("common.back")} onPress={() => router.back()} />
        <TextInput
          autoFocus
          value={text}
          onChangeText={setText}
          onSubmitEditing={() => remember(text)}
          placeholder={t("search.placeholder")}
          placeholderTextColor={colors.textMuted}
          accessibilityLabel={t("search.placeholder")}
          returnKeyType="search"
          clearButtonMode="while-editing"
          maxLength={60}
          style={[styles.input, { fontFamily: fontFamily(locale) }]}
        />
      </View>

      <DietChips value={diets} onChange={setDiets} />

      <ScrollView keyboardShouldPersistTaps="handled" contentContainerStyle={styles.pad}>
        {!active ? (
          recent.length ? (
            <>
              <View style={styles.rowHead}>
                <T style={[styles.heading, semibold]}>{t("search.recent")}</T>
                <Button kind="link" title={t("search.clearRecent")} onPress={() => forget(null)} />
              </View>
              {recent.map((s) => (
                <View key={s} style={styles.recent}>
                  <Pressable accessibilityRole="button" style={styles.flex} onPress={() => setText(s)}>
                    <T>🕘 {s}</T>
                  </Pressable>
                  <Pressable accessibilityRole="button" accessibilityLabel={t("search.forget", { query: s })} hitSlop={12} onPress={() => forget(s)}>
                    <T variant="muted">✕</T>
                  </Pressable>
                </View>
              ))}
            </>
          ) : (
            <T variant="muted" style={styles.hint}>
              {t("search.hint")}
            </T>
          )
        ) : !data && res.isFetching ? (
          <ActivityIndicator style={styles.hint} color={colors.brand} />
        ) : res.isError ? (
          <View style={styles.hint}>
            <T>{t("common.error")}</T>
            <Button kind="link" title={t("common.retry")} onPress={() => res.refetch()} />
          </View>
        ) : nothing ? (
          <T style={styles.hint}>{diet ? t("diet.none") : t("home.searchEmpty", { query: q })}</T>
        ) : data ? (
          <>
            {data.ads.map((a) => (
              <Pressable key={a.restaurant.id} onPressIn={() => remember(q)}>
                <AdCard ad={a} />
              </Pressable>
            ))}
            {data.restaurants.length ? (
              <>
                <T style={[styles.heading, semibold]}>{t("search.restaurants")}</T>
                {data.restaurants.slice(0, 5).map((r) => (
                  <Pressable key={r.id} onPressIn={() => remember(q)}>
                    <RestaurantCard r={r} />
                  </Pressable>
                ))}
              </>
            ) : null}
            {data.dishes.length ? <T style={[styles.heading, semibold]}>{t("search.dishes")}</T> : null}
            {data.dishes.map((g) => (
              <View key={g.restaurant.id} style={[styles.group, !isOpen(g.restaurant) && styles.dim]}>
                <Pressable accessibilityRole="button" onPress={() => (remember(q), openRestaurant(g.restaurant.id))}>
                  <T style={semibold}>{g.restaurant.name}</T>
                  <T variant="muted">
                    {g.restaurant.rating > 0 ? `${g.restaurant.rating.toFixed(1)} ★ · ` : ""}
                    {t("restaurant.deliveryTime", { minutes: g.restaurant.eta_minutes })}
                  </T>
                  <ClosedNote r={g.restaurant} />
                </Pressable>
                {g.dishes.map((d) => (
                  <Pressable
                    key={d.id}
                    accessibilityRole="button"
                    onPress={() => (remember(q), openRestaurant(g.restaurant.id, d.id))}
                    style={({ pressed }) => [styles.dish, pressed && styles.pressed]}
                  >
                    <VegMark veg={d.is_veg} />
                    <View style={styles.flex}>
                      <T>{d.name}</T>
                      <T variant="muted">
                        {formatMoney(locale, d.price_paise)}
                        {d.has_options ? ` · ${t("pick.customisable")}` : ""}
                        {!d.is_available ? ` · ${t("restaurant.unavailable")}` : ""}
                      </T>
                      {diet && dietFacts(t, d).length ? <T variant="muted">{dietFacts(t, d).join(" · ")}</T> : null}
                    </View>
                    {d.image_url ? <Image source={{ uri: d.image_url }} style={styles.thumb} /> : null}
                    <T style={styles.go}>›</T>
                  </Pressable>
                ))}
              </View>
            ))}
          </>
        ) : null}
      </ScrollView>
      <CartBar />
    </Screen>
  );
}

const styles = StyleSheet.create({
  flex: { flex: 1 },
  top: { flexDirection: "row", alignItems: "center", gap: space.sm, paddingTop: space.sm },
  input: { flex: 1, minHeight: touch, borderRadius: radius.md, backgroundColor: colors.surface, paddingHorizontal: space.md, fontSize: fontSize.md, color: colors.text },
  pad: { paddingBottom: 120 },
  heading: { fontSize: fontSize.lg, marginTop: space.md, marginBottom: space.xs },
  rowHead: { flexDirection: "row", alignItems: "center", justifyContent: "space-between" },
  recent: { flexDirection: "row", alignItems: "center", minHeight: touch - 8, borderBottomWidth: 1, borderBottomColor: colors.border },
  hint: { textAlign: "center", marginTop: space.xl },
  group: { borderWidth: 1, borderColor: colors.border, borderRadius: radius.md, padding: space.md, marginBottom: space.sm, gap: space.xs },
  dim: { opacity: 0.6 },
  dish: { flexDirection: "row", alignItems: "center", gap: space.sm, minHeight: touch, borderTopWidth: 1, borderTopColor: colors.border },
  pressed: { backgroundColor: colors.surface },
  thumb: { width: 48, height: 40, borderRadius: 6 },
  go: { fontSize: fontSize.lg, color: colors.textMuted },
});
