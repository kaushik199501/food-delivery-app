import type { RiderPay, RiderPayout } from "@fd/api-client";
import { formatMoney, type MessageKey } from "@fd/i18n";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { randomUUID } from "expo-crypto";
import { router } from "expo-router";
import { useState } from "react";
import { RefreshControl, ScrollView, StyleSheet, View } from "react-native";

import { Button, Card, Chip, Field, Notice, Screen, T } from "@/components/ui";
import { errorKey } from "@/lib/errors";
import { useI18n } from "@/lib/i18n";
import { advanceChoices, amountProblem, rupeesText, toPaise } from "@/lib/pay";
import { api } from "@/lib/session";
import { space } from "@/lib/theme";

const KEY = ["rider-pay"];

/** Takes a withdrawal or an advance. One id per request, so trying again after a lost connection pays once. */
function useTake(kind: "instant" | "advance") {
  const qc = useQueryClient();
  const [id, setId] = useState(() => randomUUID());
  return useMutation({
    mutationFn: async (amount: number) => {
      const body = { id, amount_paise: amount };
      const { data, error, response } =
        kind === "instant" ? await api.ledger.POST("/v1/ledger/rider/withdrawals", { body }) : await api.ledger.POST("/v1/ledger/rider/advances", { body });
      if (!data) {
        const code = (error as { error?: { code?: string } } | undefined)?.error?.code;
        // A clear no: the next try is a new request. Anything else may have gone through, so it keeps the id.
        if (response.status < 500 || code === "bank_refused") setId(randomUUID());
        throw new Error(errorKey(error));
      }
      setId(randomUUID());
      return data;
    },
    // Optimistic: the payout is listed as on its way while the bank answers.
    onMutate: async (amount) => {
      await qc.cancelQueries({ queryKey: KEY });
      const before = qc.getQueryData<RiderPay>(KEY);
      if (before) {
        const fee = kind === "instant" ? before.fee_paise : 0;
        const row: RiderPayout = {
          id,
          rider_id: "",
          kind,
          status: "sending",
          amount_paise: amount,
          fee_paise: fee,
          pay_paise: amount - fee,
          bank_last4: before.bank_last4,
          created_at: new Date().toISOString(),
        };
        qc.setQueryData<RiderPay>(KEY, { ...before, net_paise: before.net_paise - amount, payouts: [row, ...before.payouts] });
      }
      return { before };
    },
    onError: (_e, _a, ctx) => qc.setQueryData(KEY, ctx?.before),
    onSettled: () => {
      void qc.invalidateQueries({ queryKey: KEY });
      void qc.invalidateQueries({ queryKey: ["earnings"] });
    },
  });
}

/** Getting paid: the free weekly payout, taking money out now, and a small advance (#52). */
export default function PayScreen() {
  const { t, locale } = useI18n();
  const money = (p: number) => formatMoney(locale, p);
  const day = (iso: string) =>
    new Date(iso.length === 10 ? `${iso}T00:00:00` : iso).toLocaleDateString(locale === "en" ? "en-IN" : `${locale}-IN`, {
      weekday: "short",
      day: "numeric",
      month: "short",
    });
  const q = useQuery({
    queryKey: KEY,
    queryFn: async () => {
      const { data } = await api.ledger.GET("/v1/ledger/rider/money");
      if (!data) throw new Error("money");
      return data;
    },
    // A bank that hasn't answered yet is asked again every few minutes.
    refetchInterval: (s) => (s.state.data?.payouts.some((p) => p.status === "sending") ? 30_000 : false),
  });
  const p = q.data;

  return (
    <Screen>
      <ScrollView
        contentContainerStyle={styles.body}
        keyboardShouldPersistTaps="handled"
        refreshControl={<RefreshControl refreshing={q.isRefetching} onRefresh={() => void q.refetch()} />}
      >
        <Button kind="link" title={`‹ ${t("common.back")}`} onPress={() => (router.canGoBack() ? router.back() : router.replace("/"))} />
        <T variant="title" accessibilityRole="header">
          {t("rider.pay.title")}
        </T>
        {q.isError && !p ? (
          <Notice>
            <T>{t("common.error")}</T>
          </Notice>
        ) : null}
        {!p && !q.isError ? <T variant="muted">{t("common.wait")}</T> : null}
        {p ? (
          <>
            <Card>
              <T variant="muted">{p.net_paise < 0 && p.advance_paise === 0 ? t("rider.earnings.youDeposit") : t("rider.pay.owed")}</T>
              <T style={styles.big}>{money(p.advance_paise > 0 ? Math.max(0, p.net_paise) : Math.abs(p.net_paise))}</T>
              {p.bank_last4 ? <T variant="muted">{t("rider.pay.bank", { last4: p.bank_last4 })}</T> : null}
              {p.next_weekly_on ? (
                <>
                  <T style={styles.strong}>{t("rider.pay.weekly")}</T>
                  <T>{t("rider.pay.weeklyOn", { date: day(p.next_weekly_on) })}</T>
                </>
              ) : null}
            </Card>
            <Withdraw p={p} money={money} />
            {p.advance_why_not === "off" && p.advance_paise === 0 ? null : <Advance p={p} money={money} day={day} />}
            <T variant="muted">{t("rider.pay.history")}</T>
            {p.payouts.length === 0 ? <T variant="muted">{t("rider.pay.none")}</T> : null}
            {p.payouts.map((x) => (
              <View key={x.id} style={styles.row}>
                <View style={styles.flex}>
                  <T>{t(`rider.pay.kind.${x.kind}`)}</T>
                  <T variant="muted">
                    {day(x.created_at)}
                    {x.reference ? ` · ${x.reference}` : ""}
                  </T>
                  {x.status !== "paid" ? <T variant={x.status === "failed" ? "error" : "muted"}>{t(`rider.pay.status.${x.status}`)}</T> : null}
                </View>
                <T style={[styles.strong, x.status === "failed" && styles.struck]}>{money(x.pay_paise)}</T>
              </View>
            ))}
          </>
        ) : null}
      </ScrollView>
    </Screen>
  );
}

function Withdraw({ p, money }: { p: RiderPay; money: (x: number) => string }) {
  const { t } = useI18n();
  const [text, setText] = useState("");
  const take = useTake("instant");
  const amount = toPaise(text);
  const problem = text ? amountProblem(amount, p.min_paise, p.max_paise) : null;
  return (
    <Card>
      <T variant="title">{t("rider.pay.now")}</T>
      <Result take={take} money={money} />
      {p.why_not ? (
        <T>{t(`rider.pay.not.${p.why_not}`, { amount: money(p.min_paise) })}</T>
      ) : (
        <>
          <T variant="muted">{t("rider.pay.can", { amount: money(p.max_paise) })}</T>
          <Field
            label={t("rider.pay.amount")}
            value={text}
            onChangeText={setText}
            keyboardType="decimal-pad"
            placeholder={rupeesText(p.min_paise)}
            error={problem ? t(`rider.pay.${problem}`, { amount: money(problem === "least" ? p.min_paise : p.max_paise) }) : null}
          />
          <View style={styles.chips}>
            <Chip label={t("rider.pay.all")} on={amount === p.max_paise} onPress={() => setText(rupeesText(p.max_paise))} />
          </View>
          {amount !== null && !problem ? (
            <T>
              {p.fee_paise > 0
                ? t("rider.pay.youGet", { amount: money(amount - p.fee_paise), fee: money(p.fee_paise) })
                : t("rider.pay.youGetFree", { amount: money(amount) })}
            </T>
          ) : null}
          <Button
            title={amount !== null && !problem ? t("rider.pay.withdraw", { amount: money(amount) }) : t("rider.pay.now")}
            disabled={amount === null || problem !== null}
            loading={take.isPending}
            onPress={() => amount !== null && take.mutate(amount, { onSuccess: () => setText("") })}
          />
        </>
      )}
    </Card>
  );
}

function Advance({ p, money, day }: { p: RiderPay; money: (x: number) => string; day: (iso: string) => string }) {
  const { t } = useI18n();
  const choices = advanceChoices(p.advance_min_paise, p.advance_max_paise);
  const [picked, setPicked] = useState(0);
  const amount = choices.includes(picked) ? picked : choices[0];
  const take = useTake("advance");
  return (
    <Card>
      <T variant="title">{t("rider.pay.advance")}</T>
      <Result take={take} money={money} />
      {p.advance_paise > 0 ? (
        <View style={styles.row}>
          <T style={styles.flex}>{t("rider.pay.advanceLeft")}</T>
          <T style={styles.strong}>{money(p.advance_paise)}</T>
        </View>
      ) : null}
      <T variant="muted">{t("rider.pay.advanceHow")}</T>
      {p.advance_why_not === "no_bank" ? <T>{t("rider.pay.not.no_bank")}</T> : null}
      {p.advance_why_not && p.advance_why_not !== "no_bank" && p.advance_why_not !== "off" ? (
        <T>{t(`rider.pay.advanceNot.${p.advance_why_not}`, { date: p.advance_from ? day(p.advance_from) : "" })}</T>
      ) : null}
      {!p.advance_why_not && amount ? (
        <>
          <View style={styles.chips} accessibilityRole="radiogroup">
            {choices.map((c) => (
              <Chip key={c} label={money(c)} on={c === amount} onPress={() => setPicked(c)} />
            ))}
          </View>
          <Button kind="outline" title={t("rider.pay.advanceTake", { amount: money(amount) })} loading={take.isPending} onPress={() => take.mutate(amount)} />
        </>
      ) : null}
    </Card>
  );
}

/** What came of the last request. */
function Result({ take, money }: { take: ReturnType<typeof useTake>; money: (x: number) => string }) {
  const { t } = useI18n();
  if (take.error) {
    return (
      <T variant="error" accessibilityLiveRegion="polite">
        {t(take.error.message.startsWith("rider.") ? (take.error.message as MessageKey) : "common.error")}
      </T>
    );
  }
  if (!take.data) return null;
  return (
    <Notice tone="info">
      <T accessibilityLiveRegion="polite">{take.data.status === "paid" ? t("rider.pay.sent", { amount: money(take.data.pay_paise) }) : t("rider.pay.onWay")}</T>
    </Notice>
  );
}

const styles = StyleSheet.create({
  body: { gap: space.md, paddingBottom: space.xl },
  big: { fontSize: 32, lineHeight: 42, fontWeight: "700" },
  strong: { fontWeight: "600" },
  struck: { textDecorationLine: "line-through" },
  row: { flexDirection: "row", alignItems: "center", gap: space.sm, paddingVertical: space.xs },
  flex: { flex: 1 },
  chips: { flexDirection: "row", flexWrap: "wrap", gap: space.sm },
});
