import { localeNames, locales } from "@fd/i18n";
import { Pressable, StyleSheet, Text, View } from "react-native";

import { useI18n } from "@/lib/i18n";
import { colors, fontFamily, radius, space } from "@/lib/theme";

/** Three always-visible chips: one tap to switch, no menu to discover. */
export function LanguagePicker() {
  const { locale, setLocale, t } = useI18n();
  return (
    <View style={styles.row} accessibilityRole="radiogroup" accessibilityLabel={t("common.language")}>
      {locales.map((l) => {
        const on = l === locale;
        return (
          <Pressable
            key={l}
            accessibilityRole="radio"
            accessibilityState={{ selected: on }}
            onPress={() => setLocale(l)}
            hitSlop={8}
            style={[styles.chip, on && styles.chipOn]}
          >
            <Text style={[styles.text, { fontFamily: fontFamily(l, on ? "semibold" : "regular") }, on && styles.textOn]}>
              {localeNames[l]}
            </Text>
          </Pressable>
        );
      })}
    </View>
  );
}

const styles = StyleSheet.create({
  row: { flexDirection: "row", gap: space.sm },
  chip: {
    minHeight: 40,
    paddingHorizontal: space.md,
    justifyContent: "center",
    borderRadius: radius.lg,
    borderWidth: 1,
    borderColor: colors.border,
  },
  chipOn: { backgroundColor: colors.text, borderColor: colors.text },
  text: { color: colors.text, fontSize: 15 },
  textOn: { color: "#fff" },
});
