import { Pressable, StyleSheet } from "react-native";

import { colors, radius, space } from "@/lib/theme";

import { VegMark } from "./food";
import { T } from "./ui";

/** A filter that is on or off. */
export function Chip({ label, on, veg, onPress }: { label: string; on?: boolean; veg?: boolean; onPress: () => void }) {
  return (
    <Pressable accessibilityRole="button" accessibilityState={{ selected: !!on }} onPress={onPress} style={[styles.chip, on && styles.chipOn]}>
      {veg ? <VegMark veg /> : null}
      <T style={on ? styles.chipTextOn : undefined}>{label}</T>
    </Pressable>
  );
}

const styles = StyleSheet.create({
  chip: { flexDirection: "row", alignItems: "center", gap: space.xs, minHeight: 40, paddingHorizontal: space.md, borderRadius: radius.lg, borderWidth: 1, borderColor: colors.border },
  chipOn: { borderColor: colors.brand, backgroundColor: "#FDECEE" },
  chipTextOn: { color: colors.brandDark },
});
