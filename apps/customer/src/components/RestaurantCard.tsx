import type { RestaurantSummary } from "@fd/api-client";
import { formatDistance, formatMoney, formatOpensAt } from "@fd/i18n";
import { router } from "expo-router";
import { Image, Pressable, StyleSheet, View } from "react-native";

import { VegMark } from "@/components/food";
import { T } from "@/components/ui";
import { useI18n } from "@/lib/i18n";
import { colors, fontFamily, fontSize, radius, space } from "@/lib/theme";

export const isOpen = (r: RestaurantSummary) => r.is_accepting_orders && r.open_now;

const open = (id: string, dish?: string) => router.push({ pathname: "/restaurant/[id]", params: dish ? { id, dish } : { id } });

/** A full-width row in the restaurant list. */
export function RestaurantCard({ r }: { r: RestaurantSummary }) {
  const { t, locale } = useI18n();
  const closed = !isOpen(r);
  return (
    <Pressable
      accessibilityRole="button"
      onPress={() => open(r.id)}
      style={({ pressed }) => [styles.card, pressed && styles.pressed, closed && styles.closed]}
    >
      <View style={styles.cardTop}>
        <T style={[styles.name, { fontFamily: fontFamily(locale, "semibold") }]} numberOfLines={1}>
          {r.name}
        </T>
        <Rating r={r} />
      </View>
      <T variant="muted" numberOfLines={1}>
        {r.cuisines.join(", ")} · {r.area}
      </T>
      <T variant="muted">
        {t("restaurant.deliveryTime", { minutes: r.eta_minutes })} · {formatDistance(locale, r.distance_m)} ·{" "}
        {t("restaurant.costForTwo", { amount: formatMoney(locale, r.avg_cost_for_two_paise) })}
      </T>
      {r.is_pure_veg ? (
        <View style={styles.inline}>
          <VegMark veg />
          <T variant="muted">{t("home.vegOnly")}</T>
        </View>
      ) : null}
      <ClosedNote r={r} />
    </Pressable>
  );
}

/** A small card for the horizontal collection rows. */
export function MiniCard({ r }: { r: RestaurantSummary }) {
  const { t, locale } = useI18n();
  return (
    <Pressable
      accessibilityRole="button"
      onPress={() => open(r.id)}
      style={({ pressed }) => [styles.mini, pressed && styles.pressed, !isOpen(r) && styles.closed]}
    >
      {r.image_url ? <Image source={{ uri: r.image_url }} style={styles.miniImg} /> : <View style={[styles.miniImg, styles.miniPh]}><T style={styles.miniInitial}>{r.name.slice(0, 1)}</T></View>}
      <T numberOfLines={1} style={{ fontFamily: fontFamily(locale, "semibold") }}>
        {r.name}
      </T>
      <View style={styles.inline}>
        <Rating r={r} />
        <T variant="muted" style={styles.small}>
          {t("restaurant.deliveryTime", { minutes: r.eta_minutes })}
        </T>
      </View>
    </Pressable>
  );
}

function Rating({ r }: { r: RestaurantSummary }) {
  if (r.rating <= 0) return null;
  return (
    <View style={styles.rating}>
      <T style={styles.ratingText}>{r.rating.toFixed(1)} ★</T>
    </View>
  );
}

export function ClosedNote({ r }: { r: RestaurantSummary }) {
  const { t, locale } = useI18n();
  if (isOpen(r)) return null;
  return <T variant="error">{!r.open_now && r.opens_at ? `${t("open.closedNow")} · ${formatOpensAt(locale, r.opens_at)}` : t("restaurant.closed")}</T>;
}

export const openRestaurant = open;

const styles = StyleSheet.create({
  card: { paddingVertical: space.md, gap: 2 },
  pressed: { backgroundColor: colors.surface },
  closed: { opacity: 0.6 },
  cardTop: { flexDirection: "row", alignItems: "center", gap: space.sm },
  name: { flex: 1, fontSize: fontSize.lg },
  rating: { backgroundColor: colors.veg, borderRadius: radius.sm, paddingHorizontal: 6, paddingVertical: 2 },
  ratingText: { color: "#fff", fontSize: 13 },
  inline: { flexDirection: "row", alignItems: "center", gap: space.xs },
  mini: { width: 150, gap: 4, borderRadius: radius.md, padding: space.xs },
  miniImg: { width: 142, height: 96, borderRadius: radius.md, backgroundColor: colors.surface },
  miniPh: { alignItems: "center", justifyContent: "center", backgroundColor: "#FDECEE" },
  miniInitial: { fontSize: 36, color: colors.brand },
  small: { fontSize: 13 },
});
