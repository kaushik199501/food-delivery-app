import type { RiderShifts, Shift } from "@fd/api-client";
import { clockTime } from "@fd/customer-core/delays";
import { formatMoney } from "@fd/i18n";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { router } from "expo-router";
import { useState } from "react";
import { RefreshControl, ScrollView, StyleSheet, View } from "react-native";

import { Button, Card, Notice, Screen, T } from "@/components/ui";
import { errorKey } from "@/lib/errors";
import { useI18n } from "@/lib/i18n";
import { api } from "@/lib/session";
import { byDay, canCancel, dayWord, isOn, withBooking } from "@/lib/shifts";
import { colors, space } from "@/lib/theme";

/** Hours a rider can book for the next week, and how the past ones went. */
export default function ShiftsScreen() {
  const { t, locale } = useI18n();
  const qc = useQueryClient();
  const [problem, setProblem] = useState<string | null>(null);
  const list = useQuery({
    queryKey: ["shifts"],
    queryFn: async () => {
      const { data, error } = await api.dispatch.GET("/v1/dispatch/rider/shifts");
      if (error || !data) throw new Error("shifts");
      return data;
    },
    refetchInterval: 60_000,
  });
  // The home screen's answer says whether a zone is chosen.
  const home = useQuery({
    queryKey: ["home"],
    queryFn: async () => {
      const { data, error } = await api.dispatch.GET("/v1/dispatch/rider");
      if (error || !data) throw new Error("home");
      return data;
    },
  });
  const change = useMutation({
    mutationFn: async ({ id, book }: { id: string; book: boolean }) => {
      const path = { params: { path: { id } } };
      const { data, error } = book
        ? await api.dispatch.POST("/v1/dispatch/rider/shifts/{id}/book", path)
        : await api.dispatch.POST("/v1/dispatch/rider/shifts/{id}/cancel", path);
      if (error || !data) throw Object.assign(new Error("shift"), { body: error });
      return data;
    },
    // The place is taken (or given back) at once, and undone if the server says no.
    onMutate: async ({ id, book }) => {
      setProblem(null);
      await qc.cancelQueries({ queryKey: ["shifts"] });
      const before = qc.getQueryData<RiderShifts>(["shifts"]);
      if (before) qc.setQueryData<RiderShifts>(["shifts"], { ...before, shifts: withBooking(before.shifts, id, book) });
      return { before };
    },
    onError: (e: Error & { body?: unknown }, _v, ctx) => {
      if (ctx?.before) qc.setQueryData(["shifts"], ctx.before);
      setProblem(e.body ? t(errorKey(e.body)) : t("common.offline"));
      void qc.invalidateQueries({ queryKey: ["shifts"] });
    },
    onSuccess: (data) => {
      qc.setQueryData(["shifts"], data);
      void qc.invalidateQueries({ queryKey: ["home"] });
    },
  });

  const now = new Date();
  const lang = locale === "en" ? "en-IN" : `${locale}-IN`;
  const money = (p: number) => formatMoney(locale, p);
  const minutes = (n: number) =>
    new Intl.NumberFormat(lang, { style: "unit", unit: n % 60 === 0 && n > 0 ? "hour" : "minute", unitDisplay: "long" }).format(
      n % 60 === 0 && n > 0 ? n / 60 : n,
    );
  const hours = (s: Shift) => t("rider.shifts.hours", { from: clockTime(locale, s.starts_at), to: clockTime(locale, s.ends_at) });
  const dayName = (d: Date) => {
    const word = dayWord(d, now);
    return word ? t(word) : d.toLocaleDateString(lang, { weekday: "long", day: "numeric", month: "short" });
  };
  const data = list.data;

  return (
    <Screen>
      <ScrollView contentContainerStyle={styles.body} refreshControl={<RefreshControl refreshing={list.isRefetching} onRefresh={() => void list.refetch()} />}>
        <Button kind="link" title={`‹ ${t("common.back")}`} onPress={() => (router.canGoBack() ? router.back() : router.replace("/"))} />
        <T variant="title" accessibilityRole="header">
          {t("rider.shifts.title")}
        </T>
        <T variant="muted">{t("rider.shifts.intro")}</T>
        {home.data && !home.data.zone_id ? (
          <Notice>
            <T>{t("rider.shifts.noZone")}</T>
            <Button kind="link" title={t("rider.docs.mine")} onPress={() => router.push("/documents")} />
          </Notice>
        ) : null}
        {problem ? (
          <Notice tone="danger">
            <T accessibilityLiveRegion="polite">{problem}</T>
          </Notice>
        ) : null}
        {list.isLoading ? <T variant="muted">{t("common.wait")}</T> : null}
        {list.isError && !data ? <Button kind="outline" title={t("common.retry")} onPress={() => void list.refetch()} /> : null}
        {data && data.shifts.length === 0 ? <T variant="muted">{t("rider.shifts.none")}</T> : null}
        {byDay(data?.shifts ?? []).map((d) => (
          <View key={d.key} style={styles.day}>
            <T style={styles.strong}>{dayName(d.date)}</T>
            {d.shifts.map((s) => {
              const mine = s.status === "booked";
              return (
                <Card key={s.id} accent={mine}>
                  <View style={styles.row}>
                    <View style={styles.flex}>
                      <T style={styles.hours}>{hours(s)}</T>
                      {s.early ? <T style={styles.early}>{t("rider.shifts.early")}</T> : null}
                      {s.bonus_paise > 0 ? <T style={styles.bonus}>{t("rider.shifts.bonus", { amount: money(s.bonus_paise) })}</T> : null}
                      <T variant="muted">
                        {mine
                          ? isOn(s, now.getTime())
                            ? t("rider.shifts.online", { time: t("rider.shifts.minutes", { count: s.online_minutes }) })
                            : t("rider.shifts.booked")
                          : s.seats_left > 0
                            ? t("rider.shifts.seats", { count: s.seats_left })
                            : t("rider.shifts.full")}
                      </T>
                    </View>
                    {mine ? (
                      canCancel(s, data!.cancel_minutes, now.getTime()) ? (
                        <Button
                          kind="outline"
                          title={t("rider.shifts.cancel")}
                          disabled={change.isPending}
                          onPress={() => change.mutate({ id: s.id, book: false })}
                        />
                      ) : null
                    ) : (
                      <Button
                        title={t("rider.shifts.book")}
                        disabled={change.isPending || s.seats_left === 0 || Date.parse(s.starts_at) <= now.getTime()}
                        onPress={() => change.mutate({ id: s.id, book: true })}
                      />
                    )}
                  </View>
                </Card>
              );
            })}
          </View>
        ))}
        {data && data.shifts.length > 0 ? <T variant="muted">{t("rider.shifts.rules", { pct: data.attend_pct, time: minutes(data.cancel_minutes) })}</T> : null}
        {data && data.past.length > 0 ? (
          <View style={styles.day}>
            <T style={styles.strong}>{t("rider.shifts.past")}</T>
            {data.past.map((s) => (
              <View key={s.id} style={styles.past}>
                <View style={styles.flex}>
                  <T>{dayName(new Date(s.starts_at))}</T>
                  <T variant="muted">{hours(s)}</T>
                </View>
                <View style={styles.right}>
                  <T style={s.status === "attended" ? styles.bonus : styles.missed}>
                    {t(s.status === "attended" ? "rider.shifts.attended" : "rider.shifts.missed")}
                  </T>
                  <T variant="muted">
                    {s.bonus_paise > 0
                      ? `+${money(s.bonus_paise)}`
                      : t("rider.shifts.online", { time: t("rider.shifts.minutes", { count: s.online_minutes }) })}
                  </T>
                </View>
              </View>
            ))}
          </View>
        ) : null}
      </ScrollView>
    </Screen>
  );
}

const styles = StyleSheet.create({
  body: { gap: space.md, paddingBottom: space.xl },
  day: { gap: space.sm },
  row: { flexDirection: "row", alignItems: "center", gap: space.md },
  flex: { flex: 1 },
  right: { alignItems: "flex-end" },
  strong: { fontWeight: "700" },
  hours: { fontSize: 18, fontWeight: "600" },
  bonus: { color: colors.brandDark, fontWeight: "600" },
  early: { color: "#92400E", fontWeight: "600" },
  missed: { color: colors.error, fontWeight: "600" },
  past: { flexDirection: "row", alignItems: "center", paddingVertical: space.sm, borderBottomWidth: 1, borderBottomColor: colors.border },
});
