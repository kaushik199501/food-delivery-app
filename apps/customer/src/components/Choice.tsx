import { Pressable, StyleSheet, View } from "react-native";

import { T } from "@/components/ui";
import { colors, radius, space } from "@/lib/theme";

/** One option in a row of options; one is chosen at a time. */
export function Choice({ on, label, onPress }: { on: boolean; label: string; onPress: () => void }) {
  return (
    <Pressable accessibilityRole="radio" accessibilityState={{ selected: on }} onPress={onPress} style={[styles.choice, on && styles.on]}>
      <T style={on ? styles.textOn : undefined}>{label}</T>
    </Pressable>
  );
}

/** A yes/no option with an optional line under it. */
export function Check({ on, label, hint, onChange }: { on: boolean; label: string; hint?: string; onChange: (on: boolean) => void }) {
  return (
    <Pressable accessibilityRole="checkbox" accessibilityState={{ checked: on }} onPress={() => onChange(!on)} style={styles.check}>
      <View style={[styles.box, on && styles.boxOn]}>{on ? <T style={styles.tick}>✓</T> : null}</View>
      <View style={styles.flex}>
        <T>{label}</T>
        {hint ? <T variant="muted">{hint}</T> : null}
      </View>
    </Pressable>
  );
}

const styles = StyleSheet.create({
  flex: { flex: 1 },
  choice: {
    minHeight: 44,
    paddingHorizontal: space.md,
    justifyContent: "center",
    borderRadius: radius.lg,
    borderWidth: 1.5,
    borderColor: colors.border,
  },
  on: { borderColor: colors.brand, backgroundColor: "#FDECEE" },
  textOn: { color: colors.brandDark },
  check: { minHeight: 48, flexDirection: "row", alignItems: "center", gap: space.sm },
  box: { width: 24, height: 24, borderRadius: 6, borderWidth: 1.5, borderColor: colors.textMuted, alignItems: "center", justifyContent: "center" },
  boxOn: { backgroundColor: colors.brand, borderColor: colors.brand },
  tick: { color: "#fff", lineHeight: 22 },
});
