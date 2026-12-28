import type { NotifyPreferences } from "@fd/api-client";
import type { MessageKey } from "@fd/i18n";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { router } from "expo-router";
import { ActivityIndicator, ScrollView, StyleSheet, Switch, View } from "react-native";

import { Button, Screen, T } from "@/components/ui";
import { useI18n } from "@/lib/i18n";
import { api } from "@/lib/session";
import { colors, space } from "@/lib/theme";

type Toggle = Exclude<keyof NotifyPreferences, "locale" | "consent_at">;

const ORDER: { key: Toggle; label: MessageKey; hint: MessageKey }[] = [
  { key: "order_push", label: "notify.orderPush", hint: "notify.orderPushHint" },
  { key: "order_sms", label: "notify.orderSms", hint: "notify.orderSmsHint" },
];
const OFFERS: { key: Toggle; label: MessageKey }[] = [
  { key: "marketing_push", label: "notify.offersPush" },
  { key: "marketing_sms", label: "notify.offersSms" },
  { key: "marketing_whatsapp", label: "notify.offersWhatsapp" },
  { key: "marketing_email", label: "notify.offersEmail" },
];

/**
 * What we may send. Order updates are on; offers stay off until the person
 * switches them on here (that is their consent, and every offer carries a
 * one-tap unsubscribe link).
 */
export default function NotificationsScreen() {
  const { t, locale } = useI18n();
  const qc = useQueryClient();
  const prefs = useQuery({
    queryKey: ["notify-prefs"],
    queryFn: async () => {
      const { data, error } = await api.notify.GET("/v1/notify/preferences");
      if (error || !data) throw new Error("preferences");
      return data;
    },
  });

  // The switch moves at once; it moves back if saving fails.
  const save = useMutation({
    mutationFn: async (change: Partial<Record<Toggle, boolean>>) => {
      const lang = locale === "bn" || locale === "hi" ? locale : "en";
      const { data, error } = await api.notify.PUT("/v1/notify/preferences", { body: { ...change, locale: lang } });
      if (error) throw new Error(error.error.message);
      return data;
    },
    onMutate: async (change) => {
      await qc.cancelQueries({ queryKey: ["notify-prefs"] });
      const before = qc.getQueryData<NotifyPreferences>(["notify-prefs"]);
      if (before) qc.setQueryData<NotifyPreferences>(["notify-prefs"], { ...before, ...change });
      return { before };
    },
    onError: (_e, _c, ctx) => {
      if (ctx?.before) qc.setQueryData(["notify-prefs"], ctx.before);
    },
    onSuccess: (data) => qc.setQueryData(["notify-prefs"], data),
  });

  const p = prefs.data;
  const row = (key: Toggle, label: MessageKey, hint?: MessageKey) => (
    <View key={key} style={styles.row}>
      <View style={styles.flex}>
        <T>{t(label)}</T>
        {hint ? <T variant="muted">{t(hint)}</T> : null}
      </View>
      <Switch
        accessibilityLabel={t(label)}
        value={!!p?.[key]}
        onValueChange={(v) => save.mutate({ [key]: v })}
        trackColor={{ true: colors.brand, false: colors.border }}
      />
    </View>
  );

  return (
    <Screen>
      <ScrollView contentContainerStyle={styles.body}>
        <Button kind="link" title={t("common.back")} onPress={() => router.back()} />
        <T variant="title">{t("notify.title")}</T>
        {prefs.isLoading ? (
          <ActivityIndicator style={styles.loader} />
        ) : prefs.isError || !p ? (
          <View style={styles.box}>
            <T variant="error">{t("common.error")}</T>
            <Button kind="link" title={t("common.retry")} onPress={() => void prefs.refetch()} />
          </View>
        ) : (
          <>
            <View style={styles.box}>
              <T variant="muted">{t("notify.orderSection")}</T>
              {ORDER.map((o) => row(o.key, o.label, o.hint))}
            </View>
            <View style={styles.box}>
              <T variant="muted">{t("notify.offersSection")}</T>
              <T variant="muted">{t("notify.offersHint")}</T>
              {OFFERS.map((o) => row(o.key, o.label))}
            </View>
            {save.isError ? <T variant="error">{t("common.error")}</T> : null}
          </>
        )}
      </ScrollView>
    </Screen>
  );
}

const styles = StyleSheet.create({
  flex: { flex: 1 },
  body: { gap: space.md, paddingBottom: space.lg },
  loader: { marginTop: space.xl },
  box: { borderWidth: 1, borderColor: colors.border, borderRadius: 12, padding: space.md, gap: space.sm },
  row: { flexDirection: "row", alignItems: "center", gap: space.md, minHeight: 52 },
});
