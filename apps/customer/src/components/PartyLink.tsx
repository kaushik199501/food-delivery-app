import { router } from "expo-router";
import { StyleSheet, View } from "react-native";

import { Button, T } from "@/components/ui";
import { useI18n } from "@/lib/i18n";
import { usePartyTerms } from "@/lib/party";
import { colors, fontFamily, radius, space } from "@/lib/theme";

/** On a menu: the way into a party order, when the restaurant takes them. */
export function PartyLink({ restaurantId }: { restaurantId: string }) {
  const { t, locale } = useI18n();
  if (!usePartyTerms(restaurantId).data?.enabled) return null;
  return (
    <View style={styles.box}>
      <T style={{ fontFamily: fontFamily(locale, "semibold") }}>{t("party.cta")}</T>
      <T variant="muted">{t("party.ctaHint")}</T>
      <Button kind="link" title={`${t("party.open")} ›`} onPress={() => router.push({ pathname: "/party/ask", params: { restaurant: restaurantId } })} />
    </View>
  );
}

const styles = StyleSheet.create({
  box: { borderWidth: 1.5, borderColor: colors.border, borderRadius: radius.md, paddingHorizontal: space.md, paddingTop: space.sm },
});
