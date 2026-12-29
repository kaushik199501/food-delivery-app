import type { Order, RatingState } from "@fd/api-client";
import { formatMoney } from "@fd/i18n";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { router, useLocalSearchParams } from "expo-router";
import { useEffect, useState } from "react";
import { ActivityIndicator, Pressable, ScrollView, StyleSheet, TextInput, View } from "react-native";

import { StarPicker } from "@/components/Stars";
import { Button, Screen, T } from "@/components/ui";
import { errorKey } from "@fd/customer-core/errors";
import { isOn } from "@fd/customer-core/flags";
import { useFlags } from "@/lib/flags";
import { useI18n } from "@/lib/i18n";
import { tipOnline } from "@/lib/payments";
import { keepFitting, tagKey, tagsFor, tipPaise, toggle } from "@fd/customer-core/rating";
import { api } from "@/lib/session";
import { colors, fontFamily, fontSize, radius, space, touch } from "@/lib/theme";

/**
 * Rate a delivered order: stars for the food and (when a rider brought it)
 * the delivery, quick tags, an optional review, and a tip for the rider.
 */
export default function RateScreen() {
  const { id = "" } = useLocalSearchParams<{ id: string }>();
  const { t, locale } = useI18n();
  const qc = useQueryClient();
  const key = ["order", id, "rating"];

  const state = useQuery({
    queryKey: key,
    queryFn: async () => {
      const { data, error } = await api.orders.GET("/v1/orders/{id}/rating", { params: { path: { id } } });
      if (!data) throw new Error(error?.error.code ?? "error");
      return data;
    },
  });
  const order = useQuery({
    queryKey: ["order", id],
    queryFn: async () => {
      const { data, error } = await api.orders.GET("/v1/orders/{id}", { params: { path: { id } } });
      if (error) throw new Error(error.error.message);
      return data;
    },
  });

  const [food, setFood] = useState(0);
  const [ride, setRide] = useState(0);
  const [foodTags, setFoodTags] = useState<string[]>([]);
  const [rideTags, setRideTags] = useState<string[]>([]);
  const [review, setReview] = useState("");
  const [editing, setEditing] = useState(false);
  const [error, setError] = useState<string | null>(null);

  // Start from the saved rating when there is one.
  const saved = state.data?.rating;
  useEffect(() => {
    if (!saved) return;
    setFood(saved.food_stars);
    setRide(saved.delivery_stars ?? 0);
    setFoodTags(saved.food_tags);
    setRideTags(saved.delivery_tags);
    setReview(saved.review);
  }, [saved]);

  const s = state.data;
  const foodFits = tagsFor("food", food, s?.food_tags ?? []);
  const rideFits = tagsFor("delivery", ride, s?.delivery_tags ?? []);

  const rate = useMutation({
    mutationFn: async () => {
      const { data, error: body } = await api.orders.PUT("/v1/orders/{id}/rating", {
        params: { path: { id } },
        body: {
          food_stars: food,
          ...(s?.has_rider && ride ? { delivery_stars: ride } : {}),
          food_tags: keepFitting(foodTags, foodFits),
          delivery_tags: keepFitting(rideTags, rideFits),
          review: review.trim(),
        },
      });
      if (!data) throw Object.assign(new Error("rate"), { body });
      return data;
    },
    onMutate: () => setError(null),
    onSuccess: (r) => {
      qc.setQueryData<RatingState>(key, (old) => (old ? { ...old, rating: r } : old));
      setEditing(false);
    },
    onError: (e: Error & { body?: unknown }) => setError(t(errorKey(e.body))),
  });

  if (state.isLoading || order.isLoading) {
    return (
      <Screen>
        <ActivityIndicator style={styles.loader} />
      </Screen>
    );
  }
  if (!s || !order.data) {
    return (
      <Screen>
        <View style={styles.center}>
          <T>{t("common.error")}</T>
          <Button kind="link" title={t("common.retry")} onPress={() => void state.refetch()} />
        </View>
      </Screen>
    );
  }
  const o = order.data;
  const showForm = s.can_rate && (!saved || editing);
  const semibold = { fontFamily: fontFamily(locale, "semibold") };

  return (
    <Screen>
      <ScrollView contentContainerStyle={styles.body} keyboardShouldPersistTaps="handled">
        <Button kind="link" title={`‹ ${t("common.back")}`} onPress={() => router.back()} />
        <T variant="muted">{t("order.code", { code: o.code })}</T>
        <T variant="title" accessibilityRole="header">
          {t("rate.title", { name: o.restaurant_name })}
        </T>

        {showForm ? (
          <>
            <View style={styles.box}>
              <T style={[semibold, styles.centerText]}>{t("rate.food")}</T>
              <StarPicker
                value={food}
                label={t("rate.food")}
                onChange={(n) => {
                  setFood(n);
                  setFoodTags((p) => keepFitting(p, tagsFor("food", n, s.food_tags)));
                }}
              />
              <Chips tags={foodFits} picked={foodTags} onToggle={(x) => setFoodTags((p) => toggle(p, x))} />
            </View>

            {s.has_rider ? (
              <View style={styles.box}>
                <T style={[semibold, styles.centerText]}>{t("rate.delivery")}</T>
                <StarPicker
                  value={ride}
                  label={t("rate.delivery")}
                  onChange={(n) => {
                    setRide(n);
                    setRideTags((p) => keepFitting(p, tagsFor("delivery", n, s.delivery_tags)));
                  }}
                />
                <Chips tags={rideFits} picked={rideTags} onToggle={(x) => setRideTags((p) => toggle(p, x))} />
              </View>
            ) : null}

            {food > 0 ? (
              <View style={styles.box}>
                <T style={semibold}>{t("rate.reviewTitle")}</T>
                <TextInput
                  value={review}
                  onChangeText={setReview}
                  multiline
                  maxLength={1000}
                  placeholder={t("rate.reviewPlaceholder")}
                  placeholderTextColor={colors.textMuted}
                  accessibilityLabel={t("rate.reviewTitle")}
                  style={[styles.input, { fontFamily: fontFamily(locale) }]}
                />
                <T variant="muted">{t("rate.reviewHint")}</T>
              </View>
            ) : null}
            {error ? (
              <T variant="error" accessibilityLiveRegion="assertive">
                {error}
              </T>
            ) : null}
            <Button title={saved ? t("rate.update") : t("rate.submit")} disabled={!food} loading={rate.isPending} onPress={() => rate.mutate()} />
          </>
        ) : saved ? (
          <View style={[styles.box, styles.thanks]}>
            <T variant="title">{t("rate.thanks")}</T>
            <T>
              {t("rate.yourFood")} {"★".repeat(saved.food_stars)}
              {saved.delivery_stars ? ` · ${t("rate.yourDelivery")} ${"★".repeat(saved.delivery_stars)}` : ""}
            </T>
            {saved.review ? <T variant="muted">“{saved.review}”</T> : null}
            {saved.review_status === "pending" ? <T variant="muted">{t("rate.pending")}</T> : null}
            {saved.review_status === "hidden" ? <T variant="muted">{t("rate.hidden")}</T> : null}
            {saved.reply ? (
              <View style={styles.reply}>
                <T style={semibold}>{t("rate.replyFrom", { name: o.restaurant_name })}</T>
                <T>{saved.reply}</T>
              </View>
            ) : null}
            {s.can_rate ? <Button kind="link" title={t("rate.change")} onPress={() => setEditing(true)} /> : null}
          </View>
        ) : (
          <T variant="muted">{t("rate.closed")}</T>
        )}

        <TipBox state={s} order={o} />
      </ScrollView>
    </Screen>
  );
}

function Chips({ tags, picked, onToggle }: { tags: string[]; picked: string[]; onToggle: (t: string) => void }) {
  const { t } = useI18n();
  if (!tags.length) return null;
  return (
    <View style={styles.chips}>
      {tags.map((x) => {
        const on = picked.includes(x);
        return (
          <Pressable
            key={x}
            accessibilityRole="checkbox"
            accessibilityState={{ checked: on }}
            onPress={() => onToggle(x)}
            style={[styles.chip, on && styles.chipOn]}
          >
            <T style={on ? styles.chipTextOn : undefined}>{t(tagKey(x))}</T>
          </Pressable>
        );
      })}
    </View>
  );
}

function TipBox({ state: s, order: o }: { state: RatingState; order: Order }) {
  const { t, locale } = useI18n();
  const qc = useQueryClient();
  const [amount, setAmount] = useState<number | null>(s.tip_choices[1] ?? null);
  const [other, setOther] = useState("");
  const [error, setError] = useState<string | null>(null);
  const flags = useFlags(); // tips can be switched off without a release (#31)
  const key = ["order", o.id, "rating"];
  const wallet = useQuery({
    queryKey: ["wallet"],
    queryFn: async () => (await api.orders.GET("/v1/wallet", { params: { query: {} } })).data?.balance_paise ?? 0,
    enabled: s.can_tip,
  });
  const chosen = other ? tipPaise(other, s.tip_max_paise) : amount;

  const pay = useMutation({
    mutationFn: async (method: "wallet" | "online") => {
      if (!chosen) return;
      if (method === "online") {
        const code = await tipOnline(o.id, chosen);
        if (code) throw Object.assign(new Error(code), { body: { error: { code } } });
        return;
      }
      const { data, error: body } = await api.orders.POST("/v1/orders/{id}/tip", {
        params: { path: { id: o.id } },
        body: { amount_paise: chosen, method: "wallet" },
      });
      if (!data) throw Object.assign(new Error("tip"), { body });
    },
    onMutate: () => setError(null),
    onSettled: () => {
      void qc.invalidateQueries({ queryKey: key });
      void qc.invalidateQueries({ queryKey: ["wallet"] });
    },
    onError: (e: Error & { body?: unknown }) => setError(t(errorKey(e.body))),
  });

  if (s.tip?.status === "paid") {
    return (
      <View style={[styles.box, styles.thanks]}>
        <T>{t("tip.thanks", { amount: formatMoney(locale, s.tip.amount_paise) })}</T>
      </View>
    );
  }
  if (!s.can_tip || !isOn(flags.data, "tips", true)) return null;
  const semibold = { fontFamily: fontFamily(locale, "semibold") };
  const walletOk = (wallet.data ?? 0) >= (chosen ?? Infinity);

  return (
    <View style={styles.box}>
      <T style={semibold}>{t("tip.title")}</T>
      <T variant="muted">
        {s.checkout_tip_paise > 0 ? t("tip.alreadyAtCheckout", { amount: formatMoney(locale, s.checkout_tip_paise) }) : t("tip.hint")}
      </T>
      <View style={styles.chips}>
        {s.tip_choices.map((p) => {
          const on = !other && amount === p;
          return (
            <Pressable
              key={p}
              accessibilityRole="radio"
              accessibilityState={{ checked: on }}
              onPress={() => {
                setOther("");
                setAmount(p);
              }}
              style={[styles.chip, styles.tipChip, on && styles.chipOn]}
            >
              <T style={[semibold, on ? styles.chipTextOn : undefined]}>{formatMoney(locale, p)}</T>
            </Pressable>
          );
        })}
        <TextInput
          value={other}
          onChangeText={(v) => setOther(v.replace(/[^\d]/g, ""))}
          keyboardType="number-pad"
          maxLength={4}
          placeholder={t("tip.other")}
          placeholderTextColor={colors.textMuted}
          accessibilityLabel={t("tip.otherLabel", { max: formatMoney(locale, s.tip_max_paise) })}
          style={[styles.chip, styles.tipOther, { fontFamily: fontFamily(locale) }]}
        />
      </View>
      {other && !chosen ? <T variant="error">{t("tip.otherLabel", { max: formatMoney(locale, s.tip_max_paise) })}</T> : null}
      {error ? (
        <T variant="error" accessibilityLiveRegion="assertive">
          {error}
        </T>
      ) : null}
      {walletOk ? (
        <Button
          title={t("tip.payWallet", { amount: chosen ? formatMoney(locale, chosen) : "" })}
          disabled={!chosen}
          loading={pay.isPending && pay.variables === "wallet"}
          onPress={() => pay.mutate("wallet")}
        />
      ) : null}
      <Button
        kind={walletOk ? "link" : "primary"}
        title={t("tip.payOnline", { amount: chosen ? formatMoney(locale, chosen) : "" })}
        disabled={!chosen}
        loading={pay.isPending && pay.variables === "online"}
        onPress={() => pay.mutate("online")}
      />
      <T variant="muted">{t("tip.allToRider")}</T>
    </View>
  );
}

const styles = StyleSheet.create({
  loader: { marginTop: space.xl },
  center: { alignItems: "center", marginTop: space.xl, gap: space.sm },
  body: { gap: space.md, padding: space.md, paddingBottom: space.xl },
  box: { borderWidth: 1, borderColor: colors.border, borderRadius: radius.md, padding: space.md, gap: space.sm },
  thanks: { backgroundColor: "#E7F5EC", borderColor: "#E7F5EC" },
  centerText: { textAlign: "center" },
  chips: { flexDirection: "row", flexWrap: "wrap", gap: space.sm, justifyContent: "center" },
  chip: {
    minHeight: 44,
    paddingHorizontal: space.md,
    borderRadius: 22,
    borderWidth: 1,
    borderColor: colors.border,
    justifyContent: "center",
  },
  chipOn: { backgroundColor: colors.text, borderColor: colors.text },
  chipTextOn: { color: "#fff" },
  tipChip: { minWidth: 72, alignItems: "center" },
  tipOther: { minWidth: 96, fontSize: fontSize.md, color: colors.text, textAlign: "center", minHeight: touch - 8 },
  input: {
    minHeight: 96,
    borderWidth: 1,
    borderColor: colors.border,
    borderRadius: radius.sm,
    padding: space.sm,
    fontSize: fontSize.md,
    color: colors.text,
    textAlignVertical: "top",
  },
  reply: { backgroundColor: colors.background, borderRadius: radius.sm, padding: space.sm, gap: space.xs },
});
