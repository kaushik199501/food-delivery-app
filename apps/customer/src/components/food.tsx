import { formatMoney } from "@fd/i18n";
import { router } from "expo-router";
import { Pressable, StyleSheet, View } from "react-native";
import { useSafeAreaInsets } from "react-native-safe-area-context";

import { T } from "@/components/ui";
import { cartRules, useCart } from "@/lib/cart";
import { useI18n } from "@/lib/i18n";
import { colors, fontFamily, radius, space, touch } from "@/lib/theme";

/** The Indian veg / non-veg square. Shape differs too, not only colour. */
export function VegMark({ veg }: { veg: boolean }) {
  const { t } = useI18n();
  const c = veg ? colors.veg : colors.nonVeg;
  return (
    <View
      accessible
      accessibilityLabel={veg ? t("restaurant.veg") : t("restaurant.nonVeg")}
      style={[styles.vegBox, { borderColor: c }]}
    >
      <View style={veg ? [styles.vegDot, { backgroundColor: c }] : [styles.nonVegTri, { borderBottomColor: c }]} />
    </View>
  );
}

/** "Add" turns into a − 1 + stepper; changes show instantly (optimistic, local cart). */
export function QtyStepper({ qty, onAdd, onRemove, disabled }: { qty: number; onAdd: () => void; onRemove: () => void; disabled?: boolean }) {
  const { t, locale } = useI18n();
  const f = { fontFamily: fontFamily(locale, "semibold") };
  if (qty === 0) {
    return (
      <Pressable
        accessibilityRole="button"
        accessibilityLabel={t("cart.add")}
        disabled={disabled}
        onPress={onAdd}
        hitSlop={8}
        style={[styles.add, disabled && styles.dim]}
      >
        <T style={[styles.addText, f]}>{disabled ? t("restaurant.unavailable") : t("restaurant.add")}</T>
      </Pressable>
    );
  }
  return (
    <View style={styles.stepper}>
      <Pressable accessibilityRole="button" accessibilityLabel={t("cart.remove")} onPress={onRemove} hitSlop={8} style={styles.stepBtn}>
        <T style={[styles.stepText, f]}>−</T>
      </Pressable>
      <T style={[styles.stepText, f]} accessibilityLiveRegion="polite">
        {qty}
      </T>
      <Pressable accessibilityRole="button" accessibilityLabel={t("cart.add")} onPress={onAdd} hitSlop={8} style={styles.stepBtn}>
        <T style={[styles.stepText, f]}>+</T>
      </Pressable>
    </View>
  );
}

/** Sticky bar at the bottom whenever the cart has items. */
export function CartBar() {
  const { t, locale } = useI18n();
  const insets = useSafeAreaInsets();
  const count = useCart((s) => cartRules.count(s));
  const subtotal = useCart((s) => cartRules.subtotalPaise(s));
  if (count === 0) return null;
  return (
    <Pressable
      accessibilityRole="button"
      onPress={() => router.push("/cart")}
      style={({ pressed }) => [styles.bar, { marginBottom: insets.bottom + space.sm }, pressed && styles.barPressed]}
    >
      <T style={[styles.barText, { fontFamily: fontFamily(locale, "semibold") }]}>
        {t("cart.items", { count })} · {formatMoney(locale, subtotal)}
      </T>
      <T style={[styles.barText, { fontFamily: fontFamily(locale, "semibold") }]}>{t("cart.viewCart")} ›</T>
    </Pressable>
  );
}

const styles = StyleSheet.create({
  vegBox: { width: 16, height: 16, borderWidth: 1.5, borderRadius: 3, alignItems: "center", justifyContent: "center" },
  vegDot: { width: 8, height: 8, borderRadius: 4 },
  nonVegTri: {
    width: 0,
    height: 0,
    borderLeftWidth: 5,
    borderRightWidth: 5,
    borderBottomWidth: 8,
    borderLeftColor: "transparent",
    borderRightColor: "transparent",
  },
  add: {
    minWidth: 96,
    minHeight: 40,
    borderRadius: radius.sm,
    borderWidth: 1.5,
    borderColor: colors.brand,
    backgroundColor: "#fff",
    alignItems: "center",
    justifyContent: "center",
    paddingHorizontal: space.md,
  },
  addText: { color: colors.brand },
  dim: { opacity: 0.45, borderColor: colors.border },
  stepper: {
    minWidth: 96,
    minHeight: 40,
    flexDirection: "row",
    alignItems: "center",
    justifyContent: "space-between",
    borderRadius: radius.sm,
    backgroundColor: colors.brand,
  },
  stepBtn: { width: 36, height: 40, alignItems: "center", justifyContent: "center" },
  stepText: { color: "#fff", fontSize: 18 },
  bar: {
    minHeight: touch,
    marginHorizontal: space.md,
    borderRadius: radius.md,
    backgroundColor: colors.veg,
    flexDirection: "row",
    alignItems: "center",
    justifyContent: "space-between",
    paddingHorizontal: space.lg,
  },
  barPressed: { opacity: 0.9 },
  barText: { color: "#fff" },
});
