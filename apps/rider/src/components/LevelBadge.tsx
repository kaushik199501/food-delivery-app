import type { Level } from "@fd/api-client";
import { StyleSheet, View } from "react-native";

import { T } from "@/components/ui";

const TONE: Record<Level, { bg: string; dot: string; text: string }> = {
  bronze: { bg: "#F6E6DA", dot: "#A65F2B", text: "#6B3A14" },
  silver: { bg: "#E9ECEF", dot: "#7B8794", text: "#3B4652" },
  gold: { bg: "#FFF1C2", dot: "#C28A00", text: "#6B4B00" },
};

/** A rider level as a coloured pill; the name is always written out. */
export function LevelBadge({ level, label, big }: { level: Level; label: string; big?: boolean }) {
  const c = TONE[level];
  return (
    <View style={[styles.pill, big && styles.big, { backgroundColor: c.bg }]}>
      <View style={[styles.dot, big && styles.dotBig, { backgroundColor: c.dot }]} />
      <T style={[styles.text, big && styles.textBig, { color: c.text }]}>{label}</T>
    </View>
  );
}

const styles = StyleSheet.create({
  pill: { flexDirection: "row", alignItems: "center", alignSelf: "flex-start", gap: 8, borderRadius: 999, paddingHorizontal: 12, paddingVertical: 4 },
  big: { paddingHorizontal: 18, paddingVertical: 8 },
  dot: { width: 10, height: 10, borderRadius: 5 },
  dotBig: { width: 14, height: 14, borderRadius: 7 },
  text: { fontWeight: "600" },
  textBig: { fontSize: 22, lineHeight: 32, fontWeight: "700" },
});
