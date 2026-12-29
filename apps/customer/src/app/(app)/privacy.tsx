import { formatMoney } from "@fd/i18n";
import { useMutation, useQuery } from "@tanstack/react-query";
import { router } from "expo-router";
import { useState } from "react";
import { ActivityIndicator, Pressable, ScrollView, Share, StyleSheet, View } from "react-native";

import { Button, Screen, T } from "@/components/ui";
import { useI18n } from "@/lib/i18n";
import { collectMyData, consentLines, deleteProblem } from "@fd/customer-core/privacy";
import { signOut } from "@/lib/push";
import { api } from "@/lib/session";
import { colors, radius, space, touch } from "@/lib/theme";

/**
 * Your data and privacy (#31, DPDP Act): what you agreed to and when, a copy
 * of everything we hold about you, and deleting your account.
 */
export default function PrivacyScreen() {
  const { t, locale } = useI18n();
  const [confirming, setConfirming] = useState(false);
  const [giveUp, setGiveUp] = useState(false);
  const mine = useQuery({
    queryKey: ["my-data-identity"],
    queryFn: async () => {
      const { data } = await api.identity.GET("/v1/me/data", {});
      if (!data) throw new Error("my-data");
      return data;
    },
  });
  const wallet = useQuery({
    queryKey: ["wallet"],
    queryFn: async () => (await api.orders.GET("/v1/wallet", { params: { query: {} } })).data?.balance_paise ?? 0,
    enabled: confirming,
  });
  const download = useMutation({
    mutationFn: async () => {
      const all = await collectMyData(api);
      await Share.share({ title: t("privacy.downloadTitle"), message: JSON.stringify(all, null, 2) });
    },
  });
  const remove = useMutation({
    mutationFn: async () => {
      const { error } = await api.identity.POST("/v1/me/delete", { body: { give_up_wallet_paise: giveUp ? (wallet.data ?? 0) : 0 } });
      if (error) throw new Error(deleteProblem(error.error.code));
    },
    onSuccess: () => void signOut(),
  });
  const balance = wallet.data ?? 0;
  const date = new Intl.DateTimeFormat(locale, { dateStyle: "medium", timeStyle: "short" });

  return (
    <Screen>
      <ScrollView contentContainerStyle={styles.body}>
        <Button kind="link" title={t("common.back")} onPress={() => router.back()} />
        <T variant="title">{t("privacy.title")}</T>

        <View style={styles.box}>
          <T variant="muted">{t("privacy.consentSection")}</T>
          {mine.isLoading ? <ActivityIndicator /> : null}
          {mine.isError ? <T variant="error">{t("common.error")}</T> : null}
          {mine.data
            ? consentLines(mine.data.consents).map((c, i) => (
                <T key={i}>
                  {t(c.key, { what: t(`privacy.purpose.${c.purpose}` as never) })} · <T variant="muted">{date.format(new Date(c.at))}</T>
                </T>
              ))
            : null}
          <Button kind="link" title={t("privacy.offersLink")} onPress={() => router.push("/notifications")} />
        </View>

        <View style={styles.box}>
          <T variant="muted">{t("privacy.downloadSection")}</T>
          <T>{t("privacy.downloadHint")}</T>
          <Button title={t("privacy.download")} loading={download.isPending} onPress={() => download.mutate()} />
          {download.isError ? <T variant="error">{t("common.error")}</T> : null}
        </View>

        <View style={styles.box}>
          <T variant="muted">{t("privacy.deleteSection")}</T>
          <T>{t("privacy.deleteWhat")}</T>
          <T variant="muted">{t("privacy.deleteKept")}</T>
          {!confirming ? (
            <Button kind="link" title={t("privacy.deleteStart")} onPress={() => setConfirming(true)} />
          ) : (
            <View style={styles.confirm}>
              {wallet.isLoading ? <ActivityIndicator /> : null}
              {balance > 0 ? (
                <Pressable
                  accessibilityRole="checkbox"
                  accessibilityState={{ checked: giveUp }}
                  onPress={() => setGiveUp(!giveUp)}
                  style={styles.check}
                >
                  <View style={[styles.box16, giveUp && styles.box16On]} />
                  <T style={styles.flex}>{t("privacy.giveUpWallet", { amount: formatMoney(locale, balance) })}</T>
                </Pressable>
              ) : null}
              <Pressable
                accessibilityRole="button"
                disabled={remove.isPending || wallet.isLoading || (balance > 0 && !giveUp)}
                onPress={() => remove.mutate()}
                style={[styles.danger, (remove.isPending || (balance > 0 && !giveUp)) && styles.dim]}
              >
                <T style={styles.dangerText}>{remove.isPending ? t("privacy.deleting") : t("privacy.deleteConfirm")}</T>
              </Pressable>
              <Button kind="link" title={t("privacy.deleteCancel")} onPress={() => setConfirming(false)} />
              {remove.isError ? <T variant="error">{t(remove.error.message as never)}</T> : null}
            </View>
          )}
        </View>
      </ScrollView>
    </Screen>
  );
}

const styles = StyleSheet.create({
  flex: { flex: 1 },
  body: { gap: space.md, paddingBottom: space.lg },
  box: { borderWidth: 1, borderColor: colors.border, borderRadius: 12, padding: space.md, gap: space.sm },
  confirm: { gap: space.sm },
  check: { flexDirection: "row", gap: space.sm, alignItems: "center", minHeight: touch },
  box16: { width: 22, height: 22, borderRadius: 4, borderWidth: 2, borderColor: colors.border },
  box16On: { backgroundColor: colors.brand, borderColor: colors.brand },
  danger: { backgroundColor: colors.error, borderRadius: radius.md, minHeight: touch, alignItems: "center", justifyContent: "center", paddingHorizontal: space.md },
  dangerText: { color: "#fff", fontWeight: "600" },
  dim: { opacity: 0.5 },
});
