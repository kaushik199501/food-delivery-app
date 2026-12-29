import { Pressable, StyleSheet, View } from "react-native";

import { T } from "@/components/ui";
import { useI18n } from "@/lib/i18n";
import { STAR_WORDS } from "@fd/customer-core/rating";
import { colors, space } from "@/lib/theme";

/** Five big stars to tap (52 dp each), with the meaning of the choice under them. */
export function StarPicker({ value, onChange, label }: { value: number; onChange: (n: number) => void; label: string }) {
  const { t } = useI18n();
  return (
    <View accessibilityRole="radiogroup" accessibilityLabel={label} style={styles.wrap}>
      <View style={styles.row}>
        {[1, 2, 3, 4, 5].map((n) => (
          <Pressable
            key={n}
            accessibilityRole="radio"
            accessibilityState={{ checked: value === n }}
            accessibilityLabel={`${n} · ${t(STAR_WORDS[n - 1]!)}`}
            onPress={() => onChange(n)}
            hitSlop={4}
            style={styles.star}
          >
            <T style={[styles.glyph, { color: n <= value ? starColor(value) : colors.border }]}>★</T>
          </Pressable>
        ))}
      </View>
      <T variant="muted" accessibilityLiveRegion="polite">
        {value ? t(STAR_WORDS[value - 1]!) : " "}
      </T>
    </View>
  );
}

/** Green for good, amber for middling, red for bad: like the rating badges elsewhere. */
export function starColor(stars: number): string {
  return stars >= 4 ? colors.veg : stars === 3 ? "#D98E04" : colors.error;
}

const styles = StyleSheet.create({
  wrap: { alignItems: "center", gap: space.xs },
  row: { flexDirection: "row", gap: space.xs },
  star: { width: 52, height: 52, alignItems: "center", justifyContent: "center" },
  glyph: { fontSize: 40, lineHeight: 48 },
});
