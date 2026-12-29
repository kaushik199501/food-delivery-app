import type { MenuItem } from "@fd/api-client";
import { formatMoney, type MessageKey } from "@fd/i18n";
import { router } from "expo-router";
import { Pressable, StyleSheet, View } from "react-native";
import { useSafeAreaInsets } from "react-native-safe-area-context";

import { T } from "@/components/ui";
import { dietFacts } from "@fd/customer-core/diet";
import { cartRules } from "@fd/customer-core/cart";
import { useCart } from "@/lib/cart";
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

/**
 * Small facts under a dish name: egg, spice, allergens. Text as well as
 * symbols, so screen readers and first-time users get the meaning.
 */
export function DishMarks({ item }: { item: Pick<MenuItem, "contains_egg" | "spice_level" | "allergens" | "is_veg" | "calories" | "protein_g" | "diet_tags"> }) {
  const { t } = useI18n();
  const parts: string[] = [];
  if (item.contains_egg) parts.push(`🥚 ${t("dish.egg")}`);
  if (item.spice_level > 0) parts.push(`${"🌶".repeat(item.spice_level)} ${t(`dish.spice.${item.spice_level}` as MessageKey)}`);
  if (item.allergens.length) parts.push(`${t("dish.contains")} ${item.allergens.map((a) => t(`allergen.${a}` as MessageKey)).join(", ")}`);
  parts.push(...dietFacts(t, item));
  if (!parts.length) return null;
  return <T variant="muted">{parts.join(" · ")}</T>;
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
  const group = useCart((s) => s.group);
  if (count === 0 && !group) return null;
  return (
    <Pressable
      accessibilityRole="button"
      onPress={() => (group ? router.push({ pathname: "/group/[code]", params: { code: group } }) : router.push("/cart"))}
      style={({ pressed }) => [styles.bar, { marginBottom: insets.bottom + space.sm }, pressed && styles.barPressed]}
    >
      <T style={[styles.barText, { fontFamily: fontFamily(locale, "semibold") }]}>
        {t("cart.items", { count })} · {formatMoney(locale, subtotal)}
      </T>
      <T style={[styles.barText, { fontFamily: fontFamily(locale, "semibold") }]}>{t(group ? "group.title" : "cart.viewCart")} ›</T>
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
