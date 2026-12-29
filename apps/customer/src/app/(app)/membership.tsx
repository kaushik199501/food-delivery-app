import type { MemberBenefits, Membership, MemberPeriod } from "@fd/api-client";
import { errorKey } from "@fd/customer-core/errors";
import { benefitLines } from "@fd/customer-core/member";
import { type PayChoice, walletCovers } from "@fd/customer-core/payments";
import { formatMoney } from "@fd/i18n";
import { useQuery, useQueryClient } from "@tanstack/react-query";
import { randomUUID } from "expo-crypto";
import { router } from "expo-router";
import { useState } from "react";
import { ActivityIndicator, Modal, Pressable, ScrollView, StyleSheet, View } from "react-native";

import { Choice } from "@/components/Choice";
import { Button, Screen, T } from "@/components/ui";
import { useI18n } from "@/lib/i18n";
import { joinOnline, returnUrl } from "@/lib/payments";
import { api } from "@/lib/session";
import { colors, fontFamily, radius, space } from "@/lib/theme";

const KEY = ["membership"];

/** What you have, what it saved, and the plans to join or renew. */
export default function MembershipScreen() {
  const { t, locale } = useI18n();
  const qc = useQueryClient();
  const [planId, setPlanId] = useState<string>();
  const [payment, setPayment] = useState<PayChoice>("online");
  const [busy, setBusy] = useState(false);
  const [key, setKey] = useState(() => randomUUID()); // one per purchase: pressing twice buys once
  const [said, setSaid] = useState<{ good: boolean; text: string } | null>(null);
  const [cancelling, setCancelling] = useState<MemberPeriod | null>(null);
  const money = (p: number) => formatMoney(locale, p);
  const semibold = { fontFamily: fontFamily(locale, "semibold") };
  const date = new Intl.DateTimeFormat(`${locale}-IN`, { day: "numeric", month: "long", year: "numeric" });
  const day = (at: string) => date.format(new Date(at));

  const have = useQuery({
    queryKey: KEY,
    queryFn: async () => {
      const { data } = await api.orders.GET("/v1/membership");
      if (!data) throw new Error("membership");
      return data;
    },
  });
  const plans = useQuery({
    queryKey: ["member-plans"],
    staleTime: 60_000,
    queryFn: async () => {
      const { data } = await api.orders.GET("/v1/membership/plans");
      if (!data) throw new Error("plans");
      return data.plans;
    },
  });
  const wallet = useQuery({
    queryKey: ["wallet"],
    queryFn: async () => (await api.orders.GET("/v1/wallet", {})).data ?? null,
  });

  const changed = (m: Membership) => {
    qc.setQueryData(KEY, m);
    void qc.invalidateQueries({ queryKey: ["wallet"] });
    void qc.invalidateQueries({ queryKey: ["quote"] });
  };

  const current = have.data?.current;
  const next = have.data?.next;
  const plan = plans.data?.find((p) => p.id === planId) ?? plans.data?.[0];
  const canWallet = walletCovers(wallet.data?.balance_paise, plan?.price_paise);
  const method = payment === "wallet" && canWallet ? "wallet" : "online";

  async function buy() {
    if (!plan) return;
    setBusy(true);
    setSaid(null);
    try {
      const { data, error } = await api.orders.POST("/v1/membership", {
        body: { plan_id: plan.id, price_paise: plan.price_paise, method, idempotency_key: key, return_url: returnUrl() },
      });
      const done = data?.checkout_url ? await joinOnline(data.id, data.checkout_url) : data;
      if (done) {
        changed(done.membership);
        const active = done.status === "active";
        setSaid({ good: active, text: t(active ? "member.welcome" : "member.notPaid") });
      } else {
        setSaid({ good: false, text: t(errorKey(error)) });
        void plans.refetch();
      }
      setKey(randomUUID());
    } catch {
      setSaid({ good: false, text: t("common.offline") });
    } finally {
      setBusy(false);
    }
  }

  return (
    <Screen>
      <ScrollView contentContainerStyle={styles.body}>
        <Button kind="link" title={`‹ ${t("common.back")}`} onPress={() => router.back()} />
        <T variant="title" accessibilityRole="header">
          {t("member.title")}
        </T>
        {said ? (
          <T variant={said.good ? undefined : "error"} style={said.good ? styles.good : undefined} accessibilityLiveRegion="polite">
            {said.text}
          </T>
        ) : null}
        {have.isError || plans.isError ? (
          <>
            <T variant="error">{t("common.error")}</T>
            <Button title={t("common.retry")} onPress={() => (void have.refetch(), void plans.refetch())} />
          </>
        ) : !have.data || !plans.data ? (
          <ActivityIndicator style={styles.loader} color={colors.brand} />
        ) : (
          <>
            {current ? (
              <View style={styles.have}>
                <T style={semibold}>{current.name}</T>
                <T>{t("member.until", { date: day(current.ends_at) })}</T>
                <T variant="muted">{t("member.saved")}</T>
                <T style={[styles.big, semibold]}>{money(current.saved_paise)}</T>
                <T variant="muted">{t("member.orders", { count: current.orders })}</T>
                <Benefits of={current} />
                {next ? <T>{t("member.next", { from: day(next.starts_at), to: day(next.ends_at) })}</T> : null}
                {[current, next].map((p) =>
                  p?.refund_until ? (
                    <Button
                      key={p.id}
                      kind="link"
                      title={t(p === next ? "member.cancelNext" : "member.cancel", { amount: money(p.price_paise) })}
                      onPress={() => setCancelling(p)}
                    />
                  ) : null,
                )}
              </View>
            ) : null}
            {next || !plan ? null : (
              <>
                <T style={semibold}>{t(current ? "member.renewTitle" : "member.choose")}</T>
                {current ? <T>{t("member.renewHint")}</T> : null}
                {plans.data.map((p) => (
                  <Pressable
                    key={p.id}
                    accessibilityRole="radio"
                    accessibilityState={{ selected: p === plan }}
                    onPress={() => setPlanId(p.id)}
                    style={[styles.plan, p === plan && styles.on]}
                  >
                    <T style={semibold}>{p.name}</T>
                    <T>{t("member.price", { amount: money(p.price_paise), days: p.days })}</T>
                    <Benefits of={p} />
                  </Pressable>
                ))}
                {canWallet ? (
                  <View style={styles.row}>
                    <Choice on={method === "online"} label={t("cart.online")} onPress={() => setPayment("online")} />
                    <Choice
                      on={method === "wallet"}
                      label={t("cart.wallet", { amount: money(wallet.data?.balance_paise ?? 0) })}
                      onPress={() => setPayment("wallet")}
                    />
                  </View>
                ) : null}
                <Button title={t(current ? "member.renew" : "member.join", { amount: money(plan.price_paise) })} loading={busy} onPress={() => void buy()} />
                <T variant="muted">
                  {t("member.noAuto")} {plan.refund_days ? t("member.refund", { days: plan.refund_days }) : ""} {t("member.gst")}
                </T>
              </>
            )}
            {!current && !plan ? <T variant="muted">{t("member.none")}</T> : null}
          </>
        )}
      </ScrollView>
      {cancelling ? (
        <CancelSheet
          period={cancelling}
          isNext={cancelling === next}
          onClose={() => setCancelling(null)}
          onDone={(m) => {
            changed(m);
            setCancelling(null);
            setSaid({ good: true, text: t("member.cancelled") });
          }}
        />
      ) : null}
    </Screen>
  );
}

function Benefits({ of }: { of: MemberBenefits }) {
  const { t, locale } = useI18n();
  return benefitLines(t, locale, of).map((l) => <T key={l}>✓ {l}</T>);
}

/** Says what comes back and where, then cancels. */
function CancelSheet({
  period: p,
  isNext,
  onClose,
  onDone,
}: {
  period: MemberPeriod;
  isNext: boolean;
  onClose: () => void;
  onDone: (m: Membership) => void;
}) {
  const { t, locale } = useI18n();
  const [to, setTo] = useState<"source" | "wallet">(p.method === "wallet" ? "wallet" : "source");
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const amount = formatMoney(locale, p.price_paise);
  async function cancel() {
    setBusy(true);
    try {
      const { data, error: e } = await api.orders.POST("/v1/membership/{id}/cancel", { params: { path: { id: p.id } }, body: { refund_to: to } });
      if (data) return onDone(data);
      setError(t(errorKey(e)));
    } catch {
      setError(t("common.offline"));
    }
    setBusy(false);
  }
  return (
    <Modal visible transparent animationType="slide" onRequestClose={onClose}>
      <Pressable style={styles.scrim} onPress={onClose} accessibilityLabel={t("common.close")} />
      <View style={styles.sheet}>
        <T variant="title" accessibilityRole="header">
          {t("member.cancelTitle")}
        </T>
        <T>{t(isNext ? "member.cancelNextBody" : "member.cancelBody", { amount })}</T>
        {p.method === "online" ? (
          <View style={styles.row}>
            <Choice on={to === "source"} label={t("help.toSource")} onPress={() => setTo("source")} />
            <Choice on={to === "wallet"} label={t("help.toWallet")} onPress={() => setTo("wallet")} />
          </View>
        ) : null}
        {error ? <T variant="error">{error}</T> : null}
        <Button title={t(isNext ? "member.cancelNext" : "member.cancel", { amount })} loading={busy} onPress={() => void cancel()} />
        <Button kind="link" title={t("member.keep")} onPress={onClose} />
      </View>
    </Modal>
  );
}

const styles = StyleSheet.create({
  loader: { marginTop: space.xl },
  body: { gap: space.md, paddingBottom: space.lg },
  have: { backgroundColor: "#EAF6EE", borderRadius: radius.md, padding: space.md, gap: space.xs },
  big: { fontSize: 28 },
  good: { color: colors.success },
  plan: { borderWidth: 1.5, borderColor: colors.border, borderRadius: radius.md, padding: space.md, gap: space.xs },
  on: { borderColor: colors.brand, backgroundColor: "#FDECEE" },
  row: { flexDirection: "row", flexWrap: "wrap", gap: space.sm },
  scrim: { flex: 1, backgroundColor: "rgba(0,0,0,0.4)" },
  sheet: { backgroundColor: "#fff", padding: space.lg, gap: space.md },
});
