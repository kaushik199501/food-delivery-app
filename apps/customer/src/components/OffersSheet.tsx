import type { CouponOffer as Offer } from "@fd/api-client";
import { formatMoney } from "@fd/i18n";
import { useState } from "react";
import { FlatList, KeyboardAvoidingView, Modal, Platform, Pressable, StyleSheet, View } from "react-native";

import { Button, Field, T } from "@/components/ui";
import { useI18n } from "@/lib/i18n";
import { offerText } from "@fd/customer-core/offers";
import { colors, fontFamily, radius, space } from "@/lib/theme";

/**
 * Every offer for this cart, best saving first, plus a box to type a code.
 * Offers that need more food say how much, so nothing is a dead end.
 */
export function OffersSheet({
  visible,
  offers,
  onApply,
  onClose,
}: {
  visible: boolean;
  offers: Offer[];
  onApply: (code: string) => void;
  onClose: () => void;
}) {
  const { t, locale } = useI18n();
  const [code, setCode] = useState("");
  const semibold = { fontFamily: fontFamily(locale, "semibold") };
  const apply = (c: string) => {
    onApply(c.trim().toUpperCase());
    setCode("");
    onClose();
  };
  return (
    <Modal visible={visible} transparent animationType="slide" onRequestClose={onClose}>
      <Pressable style={styles.scrim} onPress={onClose} accessibilityLabel={t("common.close")} />
      <KeyboardAvoidingView behavior={Platform.OS === "ios" ? "padding" : undefined} style={styles.sheet}>
        <T variant="title" accessibilityRole="header">
          {t("offer.title")}
        </T>
        <View style={styles.codeRow}>
          <View style={styles.flex}>
            <Field
              label={t("offer.haveCode")}
              placeholder={t("offer.codePlaceholder")}
              value={code}
              onChangeText={(v) => setCode(v.replace(/\s/g, "").toUpperCase())}
              autoCapitalize="characters"
              autoCorrect={false}
              maxLength={20}
              returnKeyType="done"
              onSubmitEditing={() => code.length >= 3 && apply(code)}
            />
          </View>
          <Button title={t("offer.apply")} onPress={() => apply(code)} disabled={code.length < 3} />
        </View>
        <FlatList
          data={offers}
          keyExtractor={(o) => o.code}
          ItemSeparatorComponent={() => <View style={styles.sep} />}
          ListEmptyComponent={<T variant="muted">{t("offer.none")}</T>}
          renderItem={({ item: o }) => (
            <View style={[styles.offer, !o.usable && styles.locked]}>
              <View style={styles.flex}>
                <T style={semibold}>{offerText(t, locale, o)}</T>
                <T>{o.title}</T>
                <View style={styles.inline}>
                  <T style={styles.code}>{o.code}</T>
                  {o.restaurant_only ? <T variant="muted">{t("offer.restaurantOnly")}</T> : null}
                </View>
                {o.min_order_paise ? <T variant="muted">{t("offer.minOrder", { amount: formatMoney(locale, o.min_order_paise) })}</T> : null}
                {o.usable ? (
                  <T style={styles.good}>{t("offer.youSave", { amount: formatMoney(locale, o.savings_paise) })}</T>
                ) : (
                  <T style={styles.warn}>{t("offer.addMore", { amount: formatMoney(locale, o.gap_paise ?? 0) })}</T>
                )}
              </View>
              {o.usable ? <Button kind="link" title={t("offer.apply")} onPress={() => apply(o.code)} /> : null}
            </View>
          )}
        />
      </KeyboardAvoidingView>
    </Modal>
  );
}

const styles = StyleSheet.create({
  flex: { flex: 1 },
  scrim: { flex: 1, backgroundColor: "rgba(0,0,0,0.35)" },
  sheet: {
    maxHeight: "80%",
    backgroundColor: colors.background,
    borderTopLeftRadius: radius.lg,
    borderTopRightRadius: radius.lg,
    padding: space.lg,
    gap: space.md,
  },
  codeRow: { flexDirection: "row", alignItems: "flex-end", gap: space.sm },
  offer: { flexDirection: "row", alignItems: "center", gap: space.md, paddingVertical: space.sm },
  locked: { opacity: 0.75 },
  inline: { flexDirection: "row", alignItems: "center", gap: space.sm },
  code: {
    borderWidth: 1,
    borderStyle: "dashed",
    borderColor: colors.brand,
    color: colors.brandDark,
    paddingHorizontal: space.sm,
    borderRadius: radius.sm,
    letterSpacing: 1,
  },
  sep: { height: 1, backgroundColor: colors.border },
  good: { color: colors.success },
  warn: { color: "#8A5A00" },
});
