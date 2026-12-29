import type { GiftCard, GiftLook } from "@fd/api-client";
import { errorKey } from "@fd/customer-core/errors";
import { GIFT_AMOUNTS, GIFT_MAX, GIFT_MIN, giftAmount, giftCode, giftText, spacedCode } from "@fd/customer-core/rewards";
import { formatMoney } from "@fd/i18n";
import { useQuery, useQueryClient } from "@tanstack/react-query";
import { randomUUID } from "expo-crypto";
import { router } from "expo-router";
import { useState } from "react";
import { ActivityIndicator, Alert, ScrollView, Share, StyleSheet, View } from "react-native";

import { Choice } from "@/components/Choice";
import { Button, Field, Screen, T } from "@/components/ui";
import { useI18n } from "@/lib/i18n";
import { buyGiftOnline, returnUrl } from "@/lib/payments";
import { api } from "@/lib/session";
import { colors, fontFamily, radius, space } from "@/lib/theme";

const KEY = ["gift-cards"];
type Said = { good: boolean; text: string } | null;

/** Put a gift card in the wallet, buy one, and send or take back the ones you bought. */
export default function GiftCardsScreen() {
  const { t, locale } = useI18n();
  const semibold = { fontFamily: fontFamily(locale, "semibold") };
  const [said, setSaid] = useState<Said>(null);
  const cards = useQuery({
    queryKey: KEY,
    queryFn: async () => {
      const { data } = await api.orders.GET("/v1/gift-cards");
      if (!data) throw new Error("gift cards");
      return data.cards;
    },
  });
  return (
    <Screen>
      <ScrollView contentContainerStyle={styles.body} keyboardShouldPersistTaps="handled">
        <Button kind="link" title={`‹ ${t("common.back")}`} onPress={() => router.back()} />
        <T variant="title" accessibilityRole="header">
          {t("giftcard.title")}
        </T>
        {said ? (
          <T variant={said.good ? undefined : "error"} style={said.good ? styles.good : undefined} accessibilityLiveRegion="polite">
            {said.text}
          </T>
        ) : null}
        <Redeem onSaid={setSaid} />
        {cards.isError && !cards.data ? (
          <>
            <T variant="error">{t("common.error")}</T>
            <Button title={t("common.retry")} onPress={() => void cards.refetch()} />
          </>
        ) : !cards.data ? (
          <ActivityIndicator color={colors.brand} />
        ) : cards.data.length ? (
          <>
            <T style={semibold}>{t("giftcard.bought")}</T>
            {cards.data.map((c) => (
              <Card key={c.id} card={c} onSaid={setSaid} />
            ))}
          </>
        ) : null}
        <Buy onSaid={setSaid} />
      </ScrollView>
    </Screen>
  );
}

function Redeem({ onSaid }: { onSaid: (s: Said) => void }) {
  const { t, locale } = useI18n();
  const qc = useQueryClient();
  const semibold = { fontFamily: fontFamily(locale, "semibold") };
  const [typed, setTyped] = useState("");
  const [card, setCard] = useState<{ code: string; look: GiftLook } | null>(null);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const money = (p: number) => formatMoney(locale, p);

  async function run(work: () => Promise<void>) {
    setBusy(true);
    setError(null);
    try {
      await work();
    } catch {
      setError(t("common.offline"));
    } finally {
      setBusy(false);
    }
  }
  const look = () =>
    run(async () => {
      const code = giftCode(typed);
      if (!code) return setError(t("giftcard.err.unknown"));
      const { data, error: e } = await api.orders.POST("/v1/gift-cards/look", { body: { code } });
      if (!data) return setError(t(errorKey(e)));
      if (data.status === "active") return setCard({ code, look: data });
      setError(t(data.status === "redeemed" ? "giftcard.err.used" : data.status === "cancelled" ? "giftcard.err.back" : "giftcard.err.expired"));
    });
  const add = (code: string) =>
    run(async () => {
      const { data, error: e } = await api.orders.POST("/v1/gift-cards/redeem", { body: { code } });
      if (!data) return setError(t(errorKey(e)));
      onSaid({ good: true, text: t("giftcard.added", { amount: money(data.amount_paise), balance: money(data.balance_paise) }) });
      setCard(null);
      setTyped("");
      void qc.invalidateQueries({ queryKey: ["wallet"] });
    });

  if (card) {
    const { look: g } = card;
    return (
      <View style={styles.gift}>
        <T style={semibold}>{g.from_name ? t("giftcard.gotFrom", { name: g.from_name }) : t("giftcard.got")}</T>
        <T style={[styles.big, semibold]}>{money(g.amount_paise)}</T>
        {g.message ? <T>{g.message}</T> : null}
        {error ? <T variant="error">{error}</T> : null}
        <Button title={t("giftcard.add", { amount: money(g.amount_paise) })} loading={busy} onPress={() => void add(card.code)} />
        <Button kind="link" title={t("common.cancel")} onPress={() => setCard(null)} />
      </View>
    );
  }
  return (
    <View style={styles.part}>
      <T style={semibold}>{t("giftcard.have")}</T>
      <Field label={t("giftcard.code")} value={typed} autoCapitalize="characters" autoCorrect={false} error={error} onChangeText={setTyped} />
      <Button title={t("giftcard.see")} loading={busy} disabled={!typed.trim()} onPress={() => void look()} />
    </View>
  );
}

function Card({ card: c, onSaid }: { card: GiftCard; onSaid: (s: Said) => void }) {
  const { t, locale } = useI18n();
  const qc = useQueryClient();
  const semibold = { fontFamily: fontFamily(locale, "semibold") };
  const amount = formatMoney(locale, c.amount_paise);
  const date = new Intl.DateTimeFormat(`${locale}-IN`, { day: "numeric", month: "long", year: "numeric" });

  async function cancel() {
    try {
      const { data, error } = await api.orders.POST("/v1/gift-cards/{id}/cancel", { params: { path: { id: c.id } } });
      onSaid(data ? { good: true, text: t("giftcard.cancelled") } : { good: false, text: t(errorKey(error)) });
      void qc.invalidateQueries({ queryKey: KEY });
    } catch {
      onSaid({ good: false, text: t("common.offline") });
    }
  }
  const ask = () =>
    Alert.alert(t("giftcard.cancelTitle"), t("giftcard.cancelBody", { amount }), [
      { text: t("giftcard.keep"), style: "cancel" },
      { text: t("giftcard.cancel"), style: "destructive", onPress: () => void cancel() },
    ]);
  return (
    <View style={styles.card}>
      <T style={[styles.big, semibold]}>{amount}</T>
      <T style={c.status === "redeemed" ? styles.good : undefined}>{t(`giftcard.status.${c.status}`)}</T>
      {c.to_name ? <T>{t("giftcard.forName", { name: c.to_name })}</T> : null}
      {c.code ? (
        <>
          <T style={semibold} selectable>
            {spacedCode(c.code)}
          </T>
          {c.expires_at ? <T variant="muted">{t("giftcard.until", { date: date.format(new Date(c.expires_at)) })}</T> : null}
          <Button title={t("giftcard.send")} onPress={() => void Share.share({ message: giftText(t, locale, c) })} />
          {c.refund_until ? <Button kind="link" title={t("giftcard.cancel")} onPress={ask} /> : null}
        </>
      ) : null}
    </View>
  );
}

function Buy({ onSaid }: { onSaid: (s: Said) => void }) {
  const { t, locale } = useI18n();
  const qc = useQueryClient();
  const semibold = { fontFamily: fontFamily(locale, "semibold") };
  const money = (p: number) => formatMoney(locale, p);
  const [preset, setPreset] = useState<number | null>(GIFT_AMOUNTS[1] ?? null); // null: typed
  const [typed, setTyped] = useState("");
  const [to, setTo] = useState("");
  const [from, setFrom] = useState("");
  const [message, setMessage] = useState("");
  const [key, setKey] = useState(() => randomUUID()); // one per card: pressing twice buys once
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const amount = preset ?? giftAmount(typed);
  const range = t("giftcard.range", { min: money(GIFT_MIN), max: money(GIFT_MAX) });

  async function buy() {
    if (!amount) return setError(range);
    setBusy(true);
    setError(null);
    onSaid(null);
    try {
      const { data, error: e } = await api.orders.POST("/v1/gift-cards", {
        body: { amount_paise: amount, to_name: to, from_name: from, message, idempotency_key: key, return_url: returnUrl() },
      });
      if (!data?.checkout_url) {
        setError(t(errorKey(e)));
      } else {
        const card = await buyGiftOnline(data.card.id, data.checkout_url);
        const ready = card?.status === "active";
        onSaid({ good: ready, text: t(ready ? "giftcard.ready" : "giftcard.notPaid") });
        void qc.invalidateQueries({ queryKey: KEY });
        if (ready) {
          setTo("");
          setMessage("");
        }
      }
      setKey(randomUUID());
    } catch {
      setError(t("common.offline"));
    } finally {
      setBusy(false);
    }
  }

  return (
    <View style={styles.part}>
      <T style={semibold}>{t("giftcard.buy")}</T>
      <View style={styles.row} accessibilityRole="radiogroup">
        {GIFT_AMOUNTS.map((a) => (
          <Choice key={a} on={preset === a} label={money(a)} onPress={() => setPreset(a)} />
        ))}
        <Choice on={preset === null} label={t("giftcard.other")} onPress={() => setPreset(null)} />
      </View>
      {preset === null ? (
        <>
          <Field label={t("giftcard.other")} value={typed} keyboardType="number-pad" onChangeText={setTyped} />
          <T variant="muted">{range}</T>
        </>
      ) : null}
      <Field label={t("giftcard.to")} value={to} maxLength={60} onChangeText={setTo} />
      <Field label={t("giftcard.from")} value={from} maxLength={60} autoComplete="name" onChangeText={setFrom} />
      <Field label={t("giftcard.message")} value={message} maxLength={200} multiline placeholder={t("giftcard.messageHint")} onChangeText={setMessage} />
      {error ? <T variant="error">{error}</T> : null}
      <Button title={amount ? t("giftcard.pay", { amount: money(amount) }) : t("giftcard.buy")} loading={busy} onPress={() => void buy()} />
      <T variant="muted">{t("giftcard.rules")}</T>
    </View>
  );
}

const styles = StyleSheet.create({
  body: { gap: space.lg, paddingBottom: space.lg },
  part: { gap: space.md },
  gift: { backgroundColor: "#FFF3C9", borderRadius: radius.md, padding: space.md, gap: space.sm },
  card: { borderWidth: 1.5, borderColor: colors.border, borderRadius: radius.md, padding: space.md, gap: space.xs },
  big: { fontSize: 28, lineHeight: 40 },
  good: { color: colors.success },
  row: { flexDirection: "row", flexWrap: "wrap", gap: space.sm },
});
