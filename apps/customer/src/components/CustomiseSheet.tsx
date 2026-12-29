import type { MenuItem } from "@fd/api-client";
import { formatMoney } from "@fd/i18n";
import { useEffect, useState } from "react";
import { Modal, Pressable, ScrollView, StyleSheet, View } from "react-native";
import { useSafeAreaInsets } from "react-native-safe-area-context";

import { DishMarks, VegMark } from "@/components/food";
import { Button, T } from "@/components/ui";
import { groupRule, initialPicks, missingGroups, type Picks, summarise, type Summary, toggleAddon } from "@fd/customer-core/customise";
import { useI18n } from "@/lib/i18n";
import { colors, fontFamily, fontSize, radius, space, touch } from "@/lib/theme";

/**
 * Bottom sheet for a dish with sizes or add-ons: pick a size (radio), tick
 * extras (radio or checkbox by the group's rule), see the price change live,
 * and add. Required groups are marked and the button says what is missing.
 */
export function CustomiseSheet({ item, onClose, onAdd }: { item: MenuItem | null; onClose: () => void; onAdd: (s: Summary & { variantId?: string }) => void }) {
  const { t, locale } = useI18n();
  const insets = useSafeAreaInsets();
  const [picks, setPicks] = useState<Picks | null>(null);
  useEffect(() => setPicks(item ? initialPicks(item) : null), [item]);
  if (!item || !picks) return null;

  const semibold = { fontFamily: fontFamily(locale, "semibold") };
  const missing = missingGroups(item, picks);
  const sum = summarise(item, picks);

  return (
    <Modal visible transparent animationType="slide" onRequestClose={onClose} statusBarTranslucent>
      <Pressable style={styles.scrim} onPress={onClose} accessibilityLabel={t("common.close")} />
      <View style={[styles.sheet, { paddingBottom: insets.bottom + space.md }]} accessibilityViewIsModal>
        <View style={styles.head}>
          <VegMark veg={item.is_veg} />
          <T style={[semibold, styles.flex, { fontSize: fontSize.lg }]} accessibilityRole="header">
            {item.name}
          </T>
          <Pressable onPress={onClose} hitSlop={12} accessibilityRole="button" accessibilityLabel={t("common.close")}>
            <T style={{ fontSize: fontSize.lg }}>✕</T>
          </Pressable>
        </View>
        <DishMarks item={item} />
        <ScrollView contentContainerStyle={styles.body}>
          {item.variants.length > 0 ? (
            <View style={styles.group}>
              <View style={styles.groupHead}>
                <T style={semibold}>{t("pick.size")}</T>
                <T variant="muted">{t("pick.required")}</T>
              </View>
              {item.variants.map((v) => (
                <Option
                  key={v.id}
                  radio
                  on={picks.variantId === v.id}
                  label={v.name}
                  price={formatMoney(locale, v.price_paise)}
                  onPress={() => setPicks({ ...picks, variantId: v.id })}
                />
              ))}
            </View>
          ) : null}
          {item.addon_groups.map((g) => {
            const rule = groupRule(g.min, g.max);
            const short = missing.includes(g.id);
            return (
              <View key={g.id} style={styles.group}>
                <View style={styles.groupHead}>
                  <T style={semibold}>{g.name}</T>
                  <T variant={short ? "error" : "muted"}>{t(rule.key, { n: rule.n, m: rule.m })}</T>
                </View>
                {g.addons.map((a) => (
                  <Option
                    key={a.id}
                    radio={g.max === 1}
                    on={picks.addons[g.id]?.includes(a.id) ?? false}
                    disabled={!a.is_available}
                    veg={a.is_veg}
                    label={a.is_available ? a.name : `${a.name} · ${t("restaurant.unavailable")}`}
                    price={a.price_paise ? `+ ${formatMoney(locale, a.price_paise)}` : ""}
                    onPress={() => setPicks(toggleAddon(item, picks, g.id, a.id))}
                  />
                ))}
              </View>
            );
          })}
        </ScrollView>
        <Button
          title={missing.length ? t("pick.chooseFirst") : `${t("pick.addItem")} · ${formatMoney(locale, sum.pricePaise)}`}
          disabled={missing.length > 0}
          onPress={() => onAdd({ ...sum, variantId: picks.variantId })}
        />
      </View>
    </Modal>
  );
}

function Option({
  on,
  radio,
  label,
  price,
  veg,
  disabled,
  onPress,
}: {
  on: boolean;
  radio?: boolean;
  label: string;
  price: string;
  veg?: boolean;
  disabled?: boolean;
  onPress: () => void;
}) {
  return (
    <Pressable
      accessibilityRole={radio ? "radio" : "checkbox"}
      accessibilityState={{ checked: on, disabled: !!disabled }}
      disabled={disabled}
      onPress={onPress}
      style={[styles.option, disabled && styles.dim]}
    >
      {veg !== undefined ? <VegMark veg={veg} /> : null}
      <T style={styles.flex}>{label}</T>
      {price ? <T variant="muted">{price}</T> : null}
      <View style={[radio ? styles.radio : styles.check, on && (radio ? styles.radioOn : styles.checkOn)]}>{on ? <T style={styles.tick}>{radio ? "" : "✓"}</T> : null}</View>
    </Pressable>
  );
}

const styles = StyleSheet.create({
  scrim: { flex: 1, backgroundColor: "rgba(0,0,0,0.45)" },
  sheet: {
    maxHeight: "85%",
    backgroundColor: colors.background,
    borderTopLeftRadius: radius.lg,
    borderTopRightRadius: radius.lg,
    paddingHorizontal: space.md,
    paddingTop: space.md,
    gap: space.sm,
  },
  head: { flexDirection: "row", alignItems: "center", gap: space.sm },
  flex: { flex: 1 },
  body: { gap: space.md, paddingVertical: space.sm },
  group: { backgroundColor: colors.surface, borderRadius: radius.md, padding: space.md, gap: space.xs },
  groupHead: { flexDirection: "row", justifyContent: "space-between", alignItems: "baseline", marginBottom: space.xs },
  option: { flexDirection: "row", alignItems: "center", gap: space.sm, minHeight: touch - 8 },
  dim: { opacity: 0.45 },
  radio: { width: 22, height: 22, borderRadius: 11, borderWidth: 2, borderColor: colors.textMuted },
  check: { width: 22, height: 22, borderRadius: 5, borderWidth: 2, borderColor: colors.textMuted, alignItems: "center", justifyContent: "center" },
  radioOn: { borderColor: colors.brand, borderWidth: 7 },
  checkOn: { borderColor: colors.brand, backgroundColor: colors.brand },
  tick: { color: "#fff", fontSize: 12, lineHeight: 14 },
});
