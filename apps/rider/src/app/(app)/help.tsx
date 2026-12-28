import { formatMoney } from "@fd/i18n";
import { useQuery } from "@tanstack/react-query";
import { router } from "expo-router";
import { Linking, ScrollView, StyleSheet } from "react-native";

import { Button, Card, Screen, T } from "@/components/ui";
import { useI18n } from "@/lib/i18n";
import { api } from "@/lib/session";
import { space } from "@/lib/theme";

/**
 * Help for delivery partners: accident insurance, the government's social
 * security for gig workers, and staying safe. Plain words, one card each.
 */
export default function Help() {
  const { t, locale } = useI18n();
  const money = (p: number) => formatMoney(locale, p);
  const help = useQuery({
    queryKey: ["help"],
    queryFn: async () => {
      const { data, error } = await api.dispatch.GET("/v1/dispatch/rider/help");
      if (error || !data) throw new Error("help");
      return data;
    },
    staleTime: 60 * 60_000,
  });
  const h = help.data;

  return (
    <Screen>
      <ScrollView contentContainerStyle={styles.body}>
        <Button kind="link" title={`‹ ${t("common.back")}`} onPress={() => (router.canGoBack() ? router.back() : router.replace("/"))} />
        <T variant="title" accessibilityRole="header">
          {t("rider.help.title")}
        </T>

        <Card accent>
          <T variant="title">{t("help.chatTitle")}</T>
          <T variant="muted">{t("help.chatHint")}</T>
          <Button title={t("help.open")} onPress={() => router.push({ pathname: "/chat", params: { thread: "support:me" } })} />
        </Card>

        <Card>
          <T variant="title">{t("rider.help.insuranceTitle")}</T>
          {h && h.accident_cover_paise > 0 ? <T>{t("rider.help.accident", { amount: money(h.accident_cover_paise) })}</T> : null}
          {h && h.hospital_cover_paise > 0 ? <T>{t("rider.help.hospital", { amount: money(h.hospital_cover_paise) })}</T> : null}
          <T variant="muted">{t("rider.help.insuranceWhen")}</T>
          {h?.insurer_name ? <T>{t("rider.help.insurer", { name: h.insurer_name })}</T> : <T variant="muted">{t("rider.help.insurerSoon")}</T>}
          <T>{t("rider.help.claimTitle")}</T>
          <T>1. {t("rider.help.claim1")}</T>
          <T>2. {t("rider.help.claim2")}</T>
          <T>3. {t("rider.help.claim3")}</T>
          {h?.insurance_helpline ? (
            <Button kind="outline" title={t("rider.help.callInsurer", { phone: h.insurance_helpline })} onPress={() => void Linking.openURL(`tel:${h.insurance_helpline}`)} />
          ) : null}
        </Card>

        <Card>
          <T variant="title">{t("rider.help.ssTitle")}</T>
          <T>{t("rider.help.ss1")}</T>
          <T>{t("rider.help.ss2")}</T>
          <T>{t("rider.help.ss3")}</T>
          <Button kind="outline" title={t("rider.help.eshram")} onPress={() => void Linking.openURL("https://eshram.gov.in")} />
          <T variant="muted">{t("rider.help.ssNote")}</T>
        </Card>

        <Card>
          <T variant="title">{t("rider.help.safetyTitle")}</T>
          <T>• {t("rider.help.safety1")}</T>
          <T>• {t("rider.help.safety2")}</T>
          <T>• {t("rider.help.safety3")}</T>
          <Button kind="outline" title={t("rider.sos.call112")} onPress={() => void Linking.openURL("tel:112")} />
        </Card>
      </ScrollView>
    </Screen>
  );
}

const styles = StyleSheet.create({
  body: { gap: space.md, paddingBottom: space.xl },
});
