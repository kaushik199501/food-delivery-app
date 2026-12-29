import type { Party, PartyLine } from "@fd/api-client";
import { errorKey } from "@fd/customer-core/errors";
import { isLiveParty, PARTY_MAX_GUESTS, PARTY_MIN_GUESTS, partyEnd, partyIsFree, partyWhen, wholeNumber } from "@fd/customer-core/party";
import { formatMoney } from "@fd/i18n";
import { useQuery, useQueryClient } from "@tanstack/react-query";
import { router, useLocalSearchParams } from "expo-router";
import { useState } from "react";
import { ActivityIndicator, Alert, RefreshControl, ScrollView, StyleSheet, View } from "react-native";

import { BillDetails } from "@/components/BillDetails";
import { Choice } from "@/components/Choice";
import { VegMark } from "@/components/food";
import { Button, Field, Screen, T } from "@/components/ui";
import { useI18n } from "@/lib/i18n";
import { payPartyOnline, returnUrl } from "@/lib/payments";
import { api } from "@/lib/session";
import { colors, fontFamily, radius, space } from "@/lib/theme";

type Said = { good: boolean; text: string } | null;

/** One party order: where it stands, the restaurant's price, paying, changing and cancelling. */
export default function PartyScreen() {
  const { id = "" } = useLocalSearchParams<{ id: string }>();
  const { t, locale } = useI18n();
  const qc = useQueryClient();
  const semibold = { fontFamily: fontFamily(locale, "semibold") };
  const money = (p: number) => formatMoney(locale, p);
  const [said, setSaid] = useState<Said>(null);
  const [changing, setChanging] = useState(false);
  const party = useQuery({
    queryKey: ["party", id],
    refetchInterval: (q) => (q.state.data && isLiveParty(q.state.data) ? 30_000 : false),
    queryFn: async () => {
      const { data } = await api.orders.GET("/v1/parties/{id}", { params: { path: { id } } });
      if (!data) throw new Error("party");
      return data;
    },
  });
  const show = (p: Party) => {
    qc.setQueryData(["party", id], p);
    void qc.invalidateQueries({ queryKey: ["parties"] });
  };
  async function cancel() {
    setSaid(null);
    try {
      const { data, error } = await api.orders.POST("/v1/parties/{id}/cancel", { params: { path: { id } }, body: {} });
      if (data) show(data);
      else setSaid({ good: false, text: t(errorKey(error)) });
    } catch {
      setSaid({ good: false, text: t("common.offline") });
    }
  }
  // Says what comes back before anything is cancelled.
  function askCancel(p: Party) {
    const kept = p.paid_paise - p.cancel_refund_paise;
    const body = [
      p.paid_paise ? "" : t("party.cancelNothing"),
      p.cancel_refund_paise ? t("party.cancelBack", { amount: money(p.cancel_refund_paise) }) : "",
      kept ? t("party.cancelKept", { amount: money(kept) }) : "",
    ];
    Alert.alert(t("party.cancelTitle"), body.filter(Boolean).join("\n"), [
      { text: t("party.keep"), style: "cancel" },
      { text: t("party.cancel"), style: "destructive", onPress: () => void cancel() },
    ]);
  }

  const p = party.data;
  const back = <Button kind="link" title={`‹ ${t("common.back")}`} onPress={() => (router.canGoBack() ? router.back() : router.replace("/party"))} />;
  if (!p) {
    return (
      <Screen>
        {back}
        {party.isError ? (
          <>
            <T variant="error">{t("common.error")}</T>
            <Button title={t("common.retry")} onPress={() => void party.refetch()} />
          </>
        ) : (
          <ActivityIndicator color={colors.brand} />
        )}
      </Screen>
    );
  }
  const end = partyEnd(p);
  return (
    <Screen>
      <ScrollView
        contentContainerStyle={styles.body}
        keyboardShouldPersistTaps="handled"
        refreshControl={<RefreshControl refreshing={false} onRefresh={() => void party.refetch()} />}
      >
        {back}
        <View style={styles.part}>
          <T variant="muted">{t("order.code", { code: p.code })}</T>
          <T variant="title" accessibilityRole="header" accessibilityLiveRegion="polite">
            {t(`party.status.${p.status}`)}
          </T>
          <T>{p.restaurant_name}</T>
          <T style={semibold}>
            {partyWhen(locale, p.event_at)}, {t("party.people", { count: p.guests })}
          </T>
          <T>{p.fulfilment === "restaurant" ? `${t("party.brings")}: ${p.address}` : t("party.collect")}</T>
          {p.status === "requested" ? <T variant="muted">{t("party.replyBy", { time: partyWhen(locale, p.reply_by) })}</T> : null}
          {end ? <T>{t(end, { reason: p.close_reason ?? "" })}</T> : null}
          {p.refund_paise ? <T style={styles.good}>{t("party.refunded", { amount: money(p.refund_paise) })}</T> : null}
          {said ? (
            <T variant={said.good ? undefined : "error"} style={said.good ? styles.good : undefined} accessibilityLiveRegion="polite">
              {said.text}
            </T>
          ) : null}
        </View>
        {p.order_id ? <Button title={t("party.track")} onPress={() => router.push({ pathname: "/order/[id]", params: { id: p.order_id! } })} /> : null}
        {!isLiveParty(p) && !p.order_id ? (
          <Button title={t("party.again")} onPress={() => router.push({ pathname: "/party/ask", params: { restaurant: p.restaurant_id } })} />
        ) : null}

        {p.quote ? (
          <View style={styles.box}>
            <T style={semibold}>{t("party.theirPrice")}</T>
            {p.quote.note ? <T style={styles.note}>{p.quote.note}</T> : null}
            <Lines lines={p.quote.lines} />
            <BillDetails bill={p.quote.bill} pickup />
            {p.pay ? (
              <Pay
                key={`${p.status}-${p.quote.bill.total_paise}`}
                party={p}
                onDone={(x, s) => {
                  if (x) show(x);
                  else void party.refetch();
                  setSaid(s);
                }}
              />
            ) : null}
            {p.status === "quoted" && !changing ? <Button kind="link" title={t("party.change")} onPress={() => setChanging(true)} /> : null}
            {p.status === "quoted" && changing ? (
              <Change
                party={p}
                onClose={() => setChanging(false)}
                onDone={(x) => {
                  show(x);
                  setChanging(false);
                }}
              />
            ) : null}
          </View>
        ) : null}
        {!p.quote || p.status === "requested" ? (
          <View style={styles.part}>
            <T style={semibold}>{t("party.askedFor")}</T>
            <Lines lines={p.lines} />
            {p.note ? <T>{p.note}</T> : null}
          </View>
        ) : null}
        {p.can_cancel ? <Button kind="link" title={t("party.cancel")} onPress={() => askCancel(p)} /> : null}
      </ScrollView>
    </Screen>
  );
}

function Lines({ lines }: { lines: PartyLine[] }) {
  const { locale } = useI18n();
  return (
    <View style={styles.part}>
      {lines.map((l, n) => (
        <View key={n} style={styles.line}>
          <VegMark veg={l.is_veg} />
          <T style={styles.flex}>
            {l.quantity} × {l.name}
            {l.options ? ` (${l.options})` : ""}
          </T>
          <T>{formatMoney(locale, l.quantity * l.unit_price_paise)}</T>
        </View>
      ))}
    </View>
  );
}

function Pay({ party: p, onDone }: { party: Party; onDone: (p: Party | null, said: Said) => void }) {
  const { t, locale } = useI18n();
  const money = (n: number) => formatMoney(locale, n);
  const [method, setMethod] = useState<"online" | "wallet">("online");
  const [busy, setBusy] = useState<"deposit" | "rest" | null>(null);
  const [error, setError] = useState<string | null>(null);
  const wallet = useQuery({ queryKey: ["wallet"], queryFn: async () => (await api.orders.GET("/v1/wallet", {})).data ?? null });
  const balance = wallet.data?.balance_paise ?? 0;
  const { deposit_paise: deposit, rest_paise: rest } = p.pay!;
  const q = p.quote!;
  const least = deposit || rest;
  const by = method === "wallet" && balance < least ? "online" : method;

  async function pay(part: "deposit" | "rest") {
    setBusy(part);
    setError(null);
    try {
      const { data, error: e } = await api.orders.POST("/v1/parties/{id}/pay", {
        params: { path: { id: p.id } },
        body: { part, method: by, ...(by === "online" ? { return_url: returnUrl() } : {}) },
      });
      if (!data) {
        setError(t(errorKey(e)));
        onDone(null, null);
      } else {
        const now = data.checkout_url ? await payPartyOnline(p.id, data.checkout_url) : data.party;
        const paid = !!now && now.paid_paise > p.paid_paise;
        onDone(now ?? null, { good: paid, text: t(paid ? "party.booked" : "party.notPaid") });
      }
    } catch {
      setError(t("common.offline"));
    }
    setBusy(null);
  }
  const due = partyWhen(locale, q.balance_due_at);
  return (
    <View style={styles.pay}>
      {p.status === "quoted" ? (
        <>
          <T>{deposit ? t("party.depositRule", { time: due }) : t("party.allRule")}</T>
          <T>{partyIsFree(p) ? t("party.freeUntil", { time: partyWhen(locale, q.free_cancel_until) }) : t("party.notFree")}</T>
        </>
      ) : (
        <T>{t("party.restRule", { time: due, amount: money(q.deposit_paise) })}</T>
      )}
      {balance >= least ? (
        <View style={styles.row} accessibilityRole="radiogroup" accessibilityLabel={t("party.payHow")}>
          <Choice on={by === "online"} label={t("party.online")} onPress={() => setMethod("online")} />
          <Choice on={by === "wallet"} label={t("party.wallet", { amount: money(balance) })} onPress={() => setMethod("wallet")} />
        </View>
      ) : null}
      {error ? <T variant="error">{error}</T> : null}
      {deposit ? <Button title={t("party.payDeposit", { amount: money(deposit) })} loading={busy === "deposit"} disabled={!!busy} onPress={() => void pay("deposit")} /> : null}
      <Button
        kind={deposit ? "link" : "primary"}
        title={t(p.status === "quoted" ? "party.payAll" : "party.payRest", { amount: money(rest) })}
        loading={busy === "rest"}
        disabled={!!busy || (by === "wallet" && balance < rest)}
        onPress={() => void pay("rest")}
      />
      {p.status === "quoted" ? <T variant="muted">{t("party.priceUntil", { time: partyWhen(locale, q.expires_at) })}</T> : null}
    </View>
  );
}

function Change({ party: p, onClose, onDone }: { party: Party; onClose: () => void; onDone: (p: Party) => void }) {
  const { t } = useI18n();
  const [note, setNote] = useState("");
  const [guests, setGuests] = useState(String(p.guests));
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<string | null>(null);
  async function send() {
    const people = wholeNumber(guests, PARTY_MAX_GUESTS, PARTY_MIN_GUESTS);
    if (!people) return setError(t("party.need.guests"));
    setBusy(true);
    try {
      const { data, error: e } = await api.orders.POST("/v1/parties/{id}/change", { params: { path: { id: p.id } }, body: { note, guests: people } });
      if (data) return onDone(data);
      setError(t(errorKey(e)));
    } catch {
      setError(t("common.offline"));
    }
    setBusy(false);
  }
  return (
    <View style={styles.pay}>
      <Field label={t("party.changeHint")} value={note} maxLength={500} multiline onChangeText={setNote} />
      <Field label={t("party.guests")} value={guests} keyboardType="number-pad" onChangeText={setGuests} />
      {error ? <T variant="error">{error}</T> : null}
      <Button title={t("party.send")} loading={busy} disabled={note.trim().length < 3} onPress={() => void send()} />
      <Button kind="link" title={t("common.cancel")} onPress={onClose} />
    </View>
  );
}

const styles = StyleSheet.create({
  flex: { flex: 1 },
  body: { gap: space.lg, paddingBottom: space.xl },
  part: { gap: space.xs },
  box: { borderWidth: 1.5, borderColor: colors.border, borderRadius: radius.md, padding: space.md, gap: space.md },
  note: { backgroundColor: "#FFF3C9", borderRadius: radius.md, padding: space.md },
  line: { flexDirection: "row", gap: space.sm, alignItems: "flex-start" },
  pay: { gap: space.sm, paddingTop: space.sm, borderTopWidth: 1, borderColor: colors.border },
  row: { flexDirection: "row", flexWrap: "wrap", gap: space.sm },
  good: { color: colors.success },
});
