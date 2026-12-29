import { errorKey } from "@fd/customer-core/errors";
import { friendKey, inviteText, inviteVars } from "@fd/customer-core/rewards";
import { formatMoney } from "@fd/i18n";
import { useQuery, useQueryClient } from "@tanstack/react-query";
import { router } from "expo-router";
import { useState } from "react";
import { ActivityIndicator, ScrollView, Share, StyleSheet, View } from "react-native";

import { Button, Field, Screen, T } from "@/components/ui";
import { useI18n } from "@/lib/i18n";
import { api } from "@/lib/session";
import { colors, fontFamily, radius, space } from "@/lib/theme";

const KEY = ["referral"];

/** The customer's invite code, what it earned, and a place to type a friend's code. */
export default function InviteScreen() {
  const { t, locale } = useI18n();
  const qc = useQueryClient();
  const [code, setCode] = useState("");
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const semibold = { fontFamily: fontFamily(locale, "semibold") };
  const money = (p: number) => formatMoney(locale, p);
  const date = new Intl.DateTimeFormat(`${locale}-IN`, { day: "numeric", month: "long" });
  const ref = useQuery({
    queryKey: KEY,
    queryFn: async () => {
      const { data } = await api.orders.GET("/v1/referral");
      if (!data) throw new Error("referral");
      return data;
    },
  });

  async function use() {
    setBusy(true);
    setError(null);
    try {
      const { data, error: e } = await api.orders.POST("/v1/referral/use", { body: { code } });
      if (data) qc.setQueryData(KEY, data);
      else setError(t(errorKey(e)));
    } catch {
      setError(t("common.offline"));
    } finally {
      setBusy(false);
    }
  }

  const r = ref.data;
  const vars = r ? inviteVars(locale, r.rules) : undefined;
  return (
    <Screen>
      <ScrollView contentContainerStyle={styles.body} keyboardShouldPersistTaps="handled">
        <Button kind="link" title={`‹ ${t("common.back")}`} onPress={() => router.back()} />
        <T variant="title" accessibilityRole="header">
          {t("invite.title")}
        </T>
        {ref.isError && !r ? (
          <>
            <T variant="error">{t("common.error")}</T>
            <Button title={t("common.retry")} onPress={() => void ref.refetch()} />
          </>
        ) : !r ? (
          <ActivityIndicator style={styles.loader} color={colors.brand} />
        ) : (
          <>
            {r.rules.enabled ? (
              <View style={styles.box}>
                <T style={[styles.head, semibold]}>{t("invite.headline", vars)}</T>
                <T>{t("invite.how", vars)}</T>
                <T variant="muted">{t("invite.yourCode")}</T>
                <T style={[styles.code, semibold]} selectable>
                  {r.code}
                </T>
                <Button title={t("invite.share")} onPress={() => void Share.share({ message: inviteText(t, locale, r) })} />
                <T variant="muted">{t("invite.rules", vars)}</T>
              </View>
            ) : (
              <View style={styles.box}>
                <T style={semibold}>{t("invite.offTitle")}</T>
                <T>{t("invite.off")}</T>
              </View>
            )}
            {r.claim ? (
              <T style={r.claim.status === "rewarded" ? styles.good : undefined}>
                {t(`invite.claim.${r.claim.status}`, {
                  amount: money(r.claim.reward_paise),
                  min: money(r.claim.min_order_paise),
                  date: date.format(new Date(r.claim.expires_at)),
                })}
              </T>
            ) : null}
            {r.can_use_code ? (
              <>
                <T style={semibold}>{t("invite.haveCode")}</T>
                <Field
                  label={t("invite.codeLabel")}
                  value={code}
                  maxLength={12}
                  autoCapitalize="characters"
                  autoCorrect={false}
                  error={error}
                  onChangeText={setCode}
                />
                <Button title={t("invite.use")} loading={busy} disabled={!code.trim()} onPress={() => void use()} />
              </>
            ) : null}
            {r.friends.length ? (
              <>
                <T variant="muted">{t("invite.earned")}</T>
                <T style={[styles.head, semibold]}>{money(r.earned_paise)}</T>
                <T variant="muted">{t("invite.month", { count: r.this_month, limit: r.rules.monthly_limit })}</T>
                <T style={semibold}>{t("invite.friends")}</T>
                {r.friends.map((f) => (
                  <View key={f.joined_at} style={styles.friend}>
                    <View style={styles.flex}>
                      <T>{t(friendKey(f))}</T>
                      <T variant="muted">{t("invite.joined", { date: date.format(new Date(f.joined_at)) })}</T>
                    </View>
                    {f.status === "rewarded" && f.reward_paise ? <T style={[semibold, styles.good]}>+{money(f.reward_paise)}</T> : null}
                  </View>
                ))}
              </>
            ) : null}
          </>
        )}
      </ScrollView>
    </Screen>
  );
}

const styles = StyleSheet.create({
  flex: { flex: 1 },
  loader: { marginTop: space.xl },
  body: { gap: space.md, paddingBottom: space.lg },
  box: { backgroundColor: "#EAF6EE", borderRadius: radius.md, padding: space.md, gap: space.sm },
  head: { fontSize: 22, lineHeight: 32 },
  code: { fontSize: 28, lineHeight: 40, letterSpacing: 2 },
  good: { color: colors.success },
  friend: { flexDirection: "row", alignItems: "center", gap: space.sm, paddingVertical: space.sm, borderTopWidth: 1, borderColor: colors.border },
});
