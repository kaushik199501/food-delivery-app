import { router } from "expo-router";
import { Pressable, StyleSheet, Text } from "react-native";

import { useI18n } from "@/lib/i18n";
import { fontFamily, radius, space } from "@/lib/theme";

/** Hold for one second to send an emergency alert (a tap does nothing, so pockets can't send one). */
export function SOSButton() {
  const { t, locale } = useI18n();
  return (
    <Pressable
      accessibilityRole="button"
      accessibilityLabel={t("rider.sos.button")}
      accessibilityHint={t("rider.sos.hold")}
      delayLongPress={1000}
      onLongPress={() => router.push("/sos")}
      style={({ pressed }) => [styles.btn, pressed && styles.pressed]}
    >
      <Text style={[styles.text, { fontFamily: fontFamily(locale, "semibold") }]}>SOS</Text>
      <Text style={[styles.hint, { fontFamily: fontFamily(locale) }]}>{t("rider.sos.hold")}</Text>
    </Pressable>
  );
}

const styles = StyleSheet.create({
  btn: { borderWidth: 2, borderColor: "#B00020", borderRadius: radius.md, paddingVertical: space.sm, paddingHorizontal: space.md, alignItems: "center", minHeight: 52 },
  pressed: { backgroundColor: "#FDE2E2" },
  text: { color: "#B00020", fontSize: 20 },
  hint: { color: "#B00020", fontSize: 13 },
});
