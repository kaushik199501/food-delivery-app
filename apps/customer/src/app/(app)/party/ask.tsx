import type { PartyTerms, RestaurantPage } from "@fd/api-client";
import { labelOf } from "@fd/customer-core/addresses";
import { errorKey } from "@fd/customer-core/errors";
import { PARTY_MAX_GUESTS, PARTY_MIN_GUESTS, partyDays, partyDishes, partyNeeds, type PartyPicks, partyTimes, pickedLines, pickedPaise, wholeNumber } from "@fd/customer-core/party";
import { formatMoney } from "@fd/i18n";
import { useQuery, useQueryClient } from "@tanstack/react-query";
import { randomUUID } from "expo-crypto";
import { router, useLocalSearchParams } from "expo-router";
import { useMemo, useState } from "react";
import { ActivityIndicator, KeyboardAvoidingView, Platform, ScrollView, StyleSheet, TextInput, View } from "react-native";

import { Choice } from "@/components/Choice";
import { VegMark } from "@/components/food";
import { Button, Field, Screen, T } from "@/components/ui";
import { useDeliveryPlace } from "@/lib/addresses";
import { useI18n } from "@/lib/i18n";
import { usePartyTerms } from "@/lib/party";
import { api } from "@/lib/session";
import { colors, fontFamily, fontSize, radius, space, touch } from "@/lib/theme";

/** Asking one restaurant for a price for many people. Nothing is paid here. */
export default function PartyAskScreen() {
  const { restaurant: id = "" } = useLocalSearchParams<{ restaurant: string }>();
  const { t } = useI18n();
  const terms = usePartyTerms(id);
  const page = useQuery({
    queryKey: ["restaurant", id],
    staleTime: 5 * 60_000,
    queryFn: async () => {
      const { data, error } = await api.catalog.GET("/v1/restaurants/{id}", { params: { path: { id } } });
      if (error) throw new Error(error.error.message);
      return data;
    },
  });
  if (terms.data?.enabled && page.data) return <Form page={page.data} terms={terms.data} />;
  const failed = terms.isError || page.isError;
  return (
    <Screen>
      <Button kind="link" title={`‹ ${t("common.back")}`} onPress={() => router.back()} />
      {failed ? (
        <>
          <T variant="error">{t("common.error")}</T>
          <Button
            title={t("common.retry")}
            onPress={() => {
              void terms.refetch();
              void page.refetch();
            }}
          />
        </>
      ) : terms.data && !terms.data.enabled ? (
        <T>{t("party.off")}</T>
      ) : (
        <ActivityIndicator color={colors.brand} />
      )}
    </Screen>
  );
}

function Form({ page, terms }: { page: RestaurantPage; terms: PartyTerms }) {
  const { t, locale } = useI18n();
  const qc = useQueryClient();
  const semibold = { fontFamily: fontFamily(locale, "semibold") };
  const money = (p: number) => formatMoney(locale, p);
  const { place } = useDeliveryPlace();
  const saved = place.kind === "saved" ? place.address : undefined;

  const days = useMemo(() => partyDays(locale, terms), [locale, terms]);
  const groups = useMemo(() => partyDishes(page.menu).filter((g) => g.dishes.length), [page.menu]);
  const [day, setDay] = useState(() => days[0]?.key ?? "");
  const [start, setStart] = useState("");
  const [guests, setGuests] = useState("");
  const [brings, setBrings] = useState(terms.delivers);
  const [picks, setPicks] = useState<PartyPicks>({});
  const [shown, setShown] = useState(groups[0]?.name ?? "");
  const [note, setNote] = useState("");
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const [key, setKey] = useState(() => randomUUID()); // pressing twice asks once

  const lines = pickedLines(groups, picks);
  const total = pickedPaise(lines);
  const people = wholeNumber(guests, PARTY_MAX_GUESTS, PARTY_MIN_GUESTS);

  async function ask() {
    const missing = partyNeeds({ start: start || null, guests, brings, hasAddress: !!saved, lines: lines.length, note });
    if (missing) return setError(t(missing));
    setBusy(true);
    setError(null);
    try {
      const { data, error: e } = await api.orders.POST("/v1/parties", {
        body: {
          restaurant_id: page.restaurant.id,
          event_at: start,
          guests: people!,
          fulfilment: brings ? "restaurant" : "pickup",
          ...(brings && saved ? { address: { text: saved.text, lat: saved.lat, lng: saved.lng } } : {}),
          lines: lines.map((l) => ({ item_id: l.dish.itemId, ...(l.dish.variantId ? { variant_id: l.dish.variantId } : {}), quantity: l.quantity })),
          note,
          idempotency_key: key,
        },
      });
      if (data) {
        qc.setQueryData(["party", data.id], data);
        void qc.invalidateQueries({ queryKey: ["parties"] });
        router.replace({ pathname: "/party/[id]", params: { id: data.id } });
        return;
      }
      setError(t(errorKey(e)));
      setKey(randomUUID());
    } catch {
      setError(t("common.offline")); // the same key: the first try may have arrived
    }
    setBusy(false);
  }

  return (
    <Screen>
      <KeyboardAvoidingView style={styles.flex} behavior={Platform.OS === "ios" ? "padding" : undefined}>
        <ScrollView contentContainerStyle={styles.body} keyboardShouldPersistTaps="handled">
          <Button kind="link" title={`‹ ${t("common.back")}`} onPress={() => router.back()} />
          <T variant="title" accessibilityRole="header">
            {t("party.askTitle", { name: page.restaurant.name })}
          </T>

          <View style={styles.part}>
            <T style={semibold}>{t("party.day")}</T>
            <ScrollView horizontal showsHorizontalScrollIndicator={false} contentContainerStyle={styles.line} accessibilityRole="radiogroup">
              {days.map((d) => (
                <Choice
                  key={d.key}
                  on={d.key === day}
                  label={d.name}
                  onPress={() => {
                    setDay(d.key);
                    setStart("");
                  }}
                />
              ))}
            </ScrollView>
            <T style={semibold}>{t("party.time")}</T>
            <ScrollView horizontal showsHorizontalScrollIndicator={false} contentContainerStyle={styles.line} accessibilityRole="radiogroup">
              {partyTimes(locale, day, terms).map((x) => (
                <Choice key={x.start} on={x.start === start} label={x.label} onPress={() => setStart(x.start)} />
              ))}
            </ScrollView>
            <T variant="muted">{t("party.noticeHours", { hours: terms.min_notice_hours })}</T>
            <Field label={t("party.guests")} value={guests} keyboardType="number-pad" maxLength={5} onChangeText={setGuests} />
            <T variant="muted">{t("party.guestsRange")}</T>
          </View>

          <View style={styles.part}>
            <T style={semibold}>{t("party.how")}</T>
            {terms.delivers ? (
              <View style={styles.row} accessibilityRole="radiogroup">
                <Choice on={brings} label={t("party.brings")} onPress={() => setBrings(true)} />
                <Choice on={!brings} label={t("party.collect")} onPress={() => setBrings(false)} />
              </View>
            ) : (
              <T>
                {t("party.collectOnly")} {page.restaurant.address || page.restaurant.area}
              </T>
            )}
            {brings ? (
              <>
                <T variant="muted">{t("party.bringsHint")}</T>
                {saved ? (
                  <>
                    <T style={semibold}>{labelOf(t, saved)}</T>
                    <T>{saved.text}</T>
                    <Button kind="link" title={t("address.change")} onPress={() => router.push({ pathname: "/addresses", params: { pick: "1" } })} />
                  </>
                ) : (
                  <Button title={t("address.add")} onPress={() => router.push({ pathname: "/addresses/edit", params: { pick: "1" } })} />
                )}
              </>
            ) : null}
          </View>

          <View style={styles.part}>
            <T style={semibold}>{t("party.dishes")}</T>
            <T variant="muted">{t("party.dishesHint")}</T>
            {/* One part of the menu at a time, so the list stays short. */}
            <View style={styles.row} accessibilityRole="tablist">
              {groups.map((g) => {
                const n = g.dishes.filter((d) => picks[d.key]).length;
                return <Choice key={g.name} on={g.name === shown} label={n ? `${g.name} (${n})` : g.name} onPress={() => setShown(g.name)} />;
              })}
            </View>
            {groups
              .filter((g) => g.name === shown)
              .flatMap((g) => g.dishes)
              .map((d) => {
                const name = d.size ? `${d.name}, ${d.size}` : d.name;
                return (
                  <View key={d.key} style={styles.dish}>
                    <VegMark veg={d.isVeg} />
                    <View style={styles.flex}>
                      <T>{name}</T>
                      <T variant="muted">{money(d.pricePaise)}</T>
                      {people && !picks[d.key] ? (
                        <Button kind="link" title={t("party.fill", { count: people })} onPress={() => setPicks({ ...picks, [d.key]: String(people) })} />
                      ) : null}
                    </View>
                    <TextInput
                      style={[styles.count, { fontFamily: fontFamily(locale) }]}
                      keyboardType="number-pad"
                      maxLength={4}
                      maxFontSizeMultiplier={1.4}
                      placeholder="0"
                      placeholderTextColor={colors.textMuted}
                      accessibilityLabel={t("party.count", { name })}
                      value={picks[d.key] ?? ""}
                      onChangeText={(v) => setPicks({ ...picks, [d.key]: v.replace(/\D/g, "") })}
                    />
                  </View>
                );
              })}
          </View>
          <Field label={t("party.note")} placeholder={t("party.noteHint")} value={note} maxLength={1000} multiline onChangeText={setNote} />

          <View style={styles.sum}>
            {lines.map((l) => (
              <View key={l.dish.key} style={styles.between}>
                <T style={styles.flex}>
                  {l.quantity} × {l.dish.name}
                  {l.dish.size ? `, ${l.dish.size}` : ""}
                </T>
                <T>{money(l.quantity * l.dish.pricePaise)}</T>
              </View>
            ))}
            <View style={styles.between}>
              <T style={[styles.flex, semibold]}>{t("party.menuTotal")}</T>
              <T style={semibold}>{money(total)}</T>
            </View>
            {total < terms.min_order_paise ? <T variant="muted">{t("party.minimum", { amount: money(terms.min_order_paise) })}</T> : null}
          </View>
          {error ? (
            <T variant="error" accessibilityLiveRegion="polite">
              {error}
            </T>
          ) : null}
          <Button title={t("party.ask")} loading={busy} onPress={() => void ask()} />
          <T variant="muted">{t("party.askFree", { hours: terms.rules.reply_hours })}</T>
        </ScrollView>
      </KeyboardAvoidingView>
    </Screen>
  );
}

const styles = StyleSheet.create({
  flex: { flex: 1 },
  body: { gap: space.lg, paddingBottom: space.xl },
  part: { gap: space.sm },
  row: { flexDirection: "row", flexWrap: "wrap", gap: space.sm },
  line: { gap: space.sm },
  dish: { flexDirection: "row", alignItems: "center", gap: space.sm, paddingVertical: space.sm, borderBottomWidth: 1, borderColor: colors.border },
  count: {
    width: 76,
    minHeight: touch,
    borderWidth: 1.5,
    borderColor: colors.border,
    borderRadius: radius.md,
    textAlign: "center",
    fontSize: fontSize.lg,
    color: colors.text,
  },
  sum: { gap: space.xs, borderWidth: 1.5, borderColor: colors.border, borderRadius: radius.md, padding: space.md },
  between: { flexDirection: "row", gap: space.md },
});
