import type { Order } from "@fd/api-client";
import { formatDistance } from "@fd/i18n";
import { StyleSheet, View } from "react-native";

import { T } from "@/components/ui";
import { useI18n } from "@/lib/i18n";
import { colors, radius, space } from "@/lib/theme";
import { distanceM, etaMinutes, progress, type Point } from "@fd/customer-core/tracking";

/**
 * Where the food is, at a glance: restaurant → rider → home, with distance and
 * an arrival estimate. Updates with every rider:location push.
 */
export function RiderTracker({ order, rider, searching, otherStopFirst }: { order: Order; rider: Point | null; searching: boolean; otherStopFirst?: boolean }) {
  const { t, locale } = useI18n();
  const restaurant = { lat: order.restaurant_lat, lng: order.restaurant_lng };
  const home = order.delivery_lat !== undefined && order.delivery_lng !== undefined ? { lat: order.delivery_lat, lng: order.delivery_lng } : null;

  if (searching || !order.rider_id) {
    return (
      <View style={styles.box} accessibilityLiveRegion="polite">
        <T>{t("track.finding")}</T>
      </View>
    );
  }
  if (!rider || !home) {
    return (
      <View style={styles.box}>
        <T>{t("track.assigned")}</T>
      </View>
    );
  }

  const carrying = order.status === "picked_up";
  const target = carrying ? home : restaurant;
  const left = distanceM(rider, target);
  // Before pickup the strip shows the rider coming to the restaurant (first half);
  // after pickup, the trip from restaurant to home (second half).
  const p = carrying ? 0.5 + progress(restaurant, home, rider) / 2 : progress(home, restaurant, rider) / 2;
  // With another door first, the straight-line estimate would be too hopeful.
  const line =
    carrying && otherStopFirst
      ? t("track.otherStop")
      : carrying
        ? t("track.arriving", { minutes: etaMinutes(left), distance: formatDistance(locale, left) })
        : t("track.toRestaurant", { distance: formatDistance(locale, left) });

  return (
    <View style={styles.box} accessible accessibilityLabel={line} accessibilityLiveRegion="polite">
      <T style={styles.headline}>{line}</T>
      <View style={styles.track}>
        <View style={[styles.fill, { width: `${Math.round(p * 100)}%` }]} />
        <View style={[styles.stop, styles.stopLeft]}>
          <T style={styles.icon}>🍲</T>
        </View>
        <View style={[styles.rider, { left: `${Math.round(p * 100)}%` }]}>
          <T style={styles.icon}>🛵</T>
        </View>
        <View style={[styles.stop, styles.stopRight]}>
          <T style={styles.icon}>🏠</T>
        </View>
      </View>
      <View style={styles.labels}>
        <T variant="muted">{order.restaurant_name}</T>
        <T variant="muted">{t("track.you")}</T>
      </View>
    </View>
  );
}

const styles = StyleSheet.create({
  box: { borderWidth: 1, borderColor: colors.border, borderRadius: radius.md, padding: space.md, gap: space.md },
  headline: { fontSize: 18, fontWeight: "600" },
  track: { height: 44, justifyContent: "center", marginHorizontal: 16 },
  fill: { position: "absolute", left: 0, height: 6, borderRadius: 3, backgroundColor: colors.veg },
  stop: { position: "absolute", width: 36, height: 36, borderRadius: 18, backgroundColor: colors.surface, alignItems: "center", justifyContent: "center" },
  stopLeft: { left: -18 },
  stopRight: { right: -18 },
  rider: {
    position: "absolute",
    marginLeft: -18,
    width: 36,
    height: 36,
    borderRadius: 18,
    backgroundColor: "#fff",
    borderWidth: 2,
    borderColor: colors.veg,
    alignItems: "center",
    justifyContent: "center",
    zIndex: 2,
  },
  icon: { fontSize: 18 },
  labels: { flexDirection: "row", justifyContent: "space-between" },
});
