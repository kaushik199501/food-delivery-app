import type { Offer } from "@fd/api-client";
import { clockTime } from "@fd/customer-core/delays";
import { formatDistance, formatMoney } from "@fd/i18n";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import * as Location from "expo-location";
import { router } from "expo-router";
import { useCallback, useEffect, useState } from "react";
import { Linking, Pressable, RefreshControl, ScrollView, StyleSheet, View } from "react-native";

import { LanguagePicker } from "@/components/LanguagePicker";
import { LevelBadge } from "@/components/LevelBadge";
import { SOSButton } from "@/components/SOSButton";
import { Button, Card, Notice, Progress, Screen, T } from "@/components/ui";
import { errorKey } from "@/lib/errors";
import { useI18n } from "@/lib/i18n";
import { useOutbox } from "@/lib/outbox";
import { useRiderPushes } from "@/lib/realtime";
import { signOut } from "@/lib/push";
import { api, useSession } from "@/lib/session";
import { isOn, payReason } from "@/lib/shifts";
import { colors, radius, space } from "@/lib/theme";
import { goOffline, goOnline, LOCATION_TASK, wantsOnline, type GoOnlineResult } from "@/lib/tracking";
import { secondsLeft } from "@/lib/trip";

export default function Home() {
  const { t, locale } = useI18n();
  const qc = useQueryClient();
  const name = useSession((s) => s.tokens?.user.full_name ?? "");
  const [notice, setNotice] = useState<string | null>(null);
  const [now, setNow] = useState(() => Date.now());

  const onPush = useCallback(
    (p: { kind: string }) => {
      if (p.kind === "offers") void qc.invalidateQueries({ queryKey: ["offers"] });
      else {
        void qc.invalidateQueries({ queryKey: ["home"] });
        void qc.invalidateQueries({ queryKey: ["trip"] });
      }
    },
    [qc],
  );
  const { connected } = useRiderPushes(onPush);

  const home = useQuery({
    queryKey: ["home"],
    queryFn: async () => {
      const { data, error } = await api.dispatch.GET("/v1/dispatch/rider");
      if (error || !data) throw new Error("home");
      return data;
    },
    refetchInterval: 30_000,
  });
  const online = home.data?.online ?? false;
  const busy = home.data?.busy_order_id;
  const needsDocs = !!home.data && home.data.kyc_status !== "verified";
  const overCash = !!home.data && home.data.cash_paise >= home.data.cash_limit_paise;
  const queued = useOutbox((s) => s.queue.length);
  const problems = useOutbox((s) => s.problems);
  const dismiss = useOutbox((s) => s.dismiss);

  const incentives = useQuery({
    queryKey: ["incentives"],
    queryFn: async () => {
      const { data, error } = await api.dispatch.GET("/v1/dispatch/rider/incentives");
      if (error || !data) throw new Error("incentives");
      return data.incentives;
    },
    enabled: !needsDocs && !!home.data,
    refetchInterval: 60_000,
  });

  const offers = useQuery({
    queryKey: ["offers"],
    queryFn: async () => {
      const { data, error } = await api.dispatch.GET("/v1/dispatch/rider/offers");
      if (error || !data) throw new Error("offers");
      return data.offers;
    },
    // On a trip too: a second order on the way can be added.
    enabled: online,
    // Pushes bring offers instantly; polling covers a dropped socket.
    refetchInterval: connected ? 20_000 : 4_000,
  });
  const list = (offers.data ?? []).filter((o) => secondsLeft(o.expires_at, now) > 0 && (o.added || !busy));

  // Tick once a second while an offer is on screen, for the countdown.
  useEffect(() => {
    if (list.length === 0) return;
    const id = setInterval(() => setNow(Date.now()), 1000);
    return () => clearInterval(id);
  }, [list.length]);

  // The rider left the app online: start reporting again after a restart.
  useEffect(() => {
    void (async () => {
      if ((await wantsOnline()) && !(await Location.hasStartedLocationUpdatesAsync(LOCATION_TASK).catch(() => false))) {
        await goOnline({ title: t("rider.notify.title"), body: t("rider.notify.body") }).catch(() => undefined);
        void qc.invalidateQueries({ queryKey: ["home"] });
      }
    })();
    // Only on first mount; t and qc are stable enough for a one-off resume.
  }, []);

  const explain: Record<Exclude<GoOnlineResult, "ok">, string> = {
    no_permission: t("rider.online.noPermission"),
    foreground_only: t("rider.online.foregroundOnly"),
    no_fix: t("rider.online.noFix"),
  };

  const toggle = useMutation({
    mutationFn: async (next: boolean) => {
      if (!next) return goOffline().then(() => "ok" as const);
      return goOnline({ title: t("rider.notify.title"), body: t("rider.notify.body") });
    },
    onMutate: (next) => {
      setNotice(null);
      qc.setQueryData(["home"], (h: typeof home.data) => (h ? { ...h, online: next } : h));
    },
    onSuccess: (res, next) => {
      if (res !== "ok") setNotice(explain[res]);
      if (next && (res === "no_permission" || res === "no_fix")) qc.setQueryData(["home"], (h: typeof home.data) => (h ? { ...h, online: false } : h));
    },
    onError: (e: Error & { body?: unknown }) => {
      qc.setQueryData(["home"], (h: typeof home.data) => (h ? { ...h, online: false } : h));
      setNotice(e.body ? t(errorKey(e.body)) : t("common.offline"));
    },
    onSettled: () => qc.invalidateQueries({ queryKey: ["home"] }),
  });

  const accept = useMutation({
    mutationFn: async (o: Offer) => {
      const { error } = await api.dispatch.POST("/v1/dispatch/rider/offers/{orderID}/accept", { params: { path: { orderID: o.order_id } } });
      if (error) throw Object.assign(new Error("accept"), { body: error });
    },
    onSuccess: () => {
      void qc.invalidateQueries({ queryKey: ["home"] });
      void qc.invalidateQueries({ queryKey: ["trip"] });
      void qc.invalidateQueries({ queryKey: ["offers"] });
      router.push("/trip");
    },
    onError: (e: Error & { body?: unknown }) => {
      setNotice(t(errorKey(e.body)));
      void qc.invalidateQueries({ queryKey: ["offers"] });
    },
  });

  const decline = useMutation({
    mutationFn: async (o: Offer) => {
      await api.dispatch.POST("/v1/dispatch/rider/offers/{orderID}/decline", { params: { path: { orderID: o.order_id } } });
    },
    onMutate: (o) => qc.setQueryData<Offer[]>(["offers"], (old) => old?.filter((x) => x.order_id !== o.order_id)),
    onSettled: () => qc.invalidateQueries({ queryKey: ["offers"] }),
  });

  const money = (p: number) => formatMoney(locale, p);
  const shift = home.data?.next_shift;
  const shiftOn = !!shift && isOn(shift, home.dataUpdatedAt);

  return (
    <Screen>
      <ScrollView
        contentContainerStyle={styles.body}
        refreshControl={<RefreshControl refreshing={home.isRefetching} onRefresh={() => void qc.invalidateQueries()} />}
      >
        <View style={styles.header}>
          <T variant="title" accessibilityRole="header">
            {name ? t("home.greeting", { name: name.split(" ")[0] ?? name }) : t("rider.title")}
          </T>
          <LanguagePicker />
        </View>

        {needsDocs ? (
          <Card accent>
            <T variant="title">{t("rider.docs.needTitle")}</T>
            <T variant="muted">{home.data?.kyc_status === "failed" ? t("rider.docs.needFailed") : t("rider.docs.needHint")}</T>
            <Button title={t("rider.docs.open")} onPress={() => router.push("/documents")} />
          </Card>
        ) : null}

        {problems.map((p) => (
          <Notice key={p.orderId} tone="danger">
            <T>{t("rider.queue.rejected", { code: p.code })}</T>
            <Button kind="link" title={t("common.close")} onPress={() => dismiss(p.orderId)} />
          </Notice>
        ))}
        {queued > 0 ? (
          <Notice tone="info">
            <T>{t("rider.queue.waiting", { count: queued })}</T>
          </Notice>
        ) : null}

        <Pressable
          accessibilityRole="switch"
          accessibilityState={{ checked: online, busy: toggle.isPending }}
          accessibilityLabel={online ? t("rider.online.on") : t("rider.online.off")}
          onPress={() => toggle.mutate(!online)}
          disabled={toggle.isPending || home.isLoading || needsDocs || (!!busy && online)}
          style={[styles.toggle, online ? styles.toggleOn : styles.toggleOff]}
        >
          <View style={[styles.knob, online && styles.knobOn]} />
          <View style={styles.flex}>
            <T style={[styles.toggleTitle, online && styles.toggleHintOn]}>{online ? t("rider.online.on") : t("rider.online.off")}</T>
            <T style={online ? styles.toggleHintOn : undefined} variant={online ? "body" : "muted"}>
              {online ? (busy ? t("rider.online.busyHint") : t("rider.online.onHint")) : t("rider.online.offHint")}
            </T>
          </View>
        </Pressable>
        {notice ? (
          <View style={styles.notice}>
            <T>{notice}</T>
            {notice === explain.foreground_only || notice === explain.no_permission ? (
              <Button kind="link" title={t("rider.online.openSettings")} onPress={() => void Linking.openSettings()} />
            ) : null}
          </View>
        ) : null}

        {home.data?.boost ? (
          <Notice>
            <T style={styles.strong}>{t(`rider.boost.${home.data.boost.reason}`)}</T>
            <T>{t("rider.boost.line", { amount: money(home.data.boost.extra_paise), time: clockTime(locale, home.data.boost.ends_at) })}</T>
          </Notice>
        ) : null}

        {busy ? (
          <Card accent>
            <T variant="title">{t("rider.current.title")}</T>
            <T variant="muted">{t("rider.current.hint")}</T>
            <Button title={t("rider.current.open")} onPress={() => router.push("/trip")} />
          </Card>
        ) : null}

        {online ? (
          list.length === 0 ? (
            busy ? null : (
              <Card>
                <T>{t("rider.offers.waiting")}</T>
                <T variant="muted">{connected ? t("rider.offers.waitingHint") : t("rider.offers.reconnecting")}</T>
              </Card>
            )
          ) : (
            list.map((o) => {
              const left = secondsLeft(o.expires_at, now);
              return (
                <Card key={o.order_id} accent>
                  {o.added ? <T variant="title">{t("rider.offers.addTitle")}</T> : null}
                  <View style={styles.offerTop}>
                    <T style={o.added ? [styles.flex, styles.added] : styles.payout}>
                      {o.added ? t("rider.offers.addPay", { amount: money(o.payout_paise) }) : money(o.payout_paise)}
                    </T>
                    <View style={[styles.timer, left <= 10 && styles.timerLow]} accessibilityLabel={t("rider.offers.secondsLeft", { seconds: left })}>
                      <T style={styles.timerText}>{left}s</T>
                    </View>
                  </View>
                  {o.extra_paise ? <T style={styles.extra}>{t(`rider.offers.extra.${payReason(o.extra_reason)}`, { amount: money(o.extra_paise) })}</T> : null}
                  {o.added ? (
                    <T>
                      {(o.extra_m ?? 0) >= 100 ? t("rider.offers.addExtra", { distance: formatDistance(locale, o.extra_m ?? 0) }) : t("rider.offers.addNone")}
                    </T>
                  ) : (
                    <>
                      <T>{t("rider.offers.pickup", { distance: formatDistance(locale, o.pickup_m) })}</T>
                      <T>{t("rider.offers.drop", { distance: formatDistance(locale, o.trip_m) })}</T>
                    </>
                  )}
                  <View style={styles.row}>
                    <View style={styles.flex}>
                      <Button kind="outline" title={t("rider.offers.decline")} onPress={() => decline.mutate(o)} disabled={accept.isPending} />
                    </View>
                    <View style={styles.flex2}>
                      <Button
                        title={o.added ? t("rider.offers.addAccept") : t("rider.offers.accept")}
                        onPress={() => accept.mutate(o)}
                        loading={accept.isPending && accept.variables?.order_id === o.order_id}
                      />
                    </View>
                  </View>
                </Card>
              );
            })
          )
        ) : null}

        {shift ? (
          <Pressable accessibilityRole="button" onPress={() => router.push("/shifts")}>
            <Card>
              <T variant="muted">{shiftOn ? t("rider.shifts.now") : t("rider.shifts.next")}</T>
              <T style={styles.strong}>
                {t("rider.shifts.hours", {
                  from: new Date(shift.starts_at).toLocaleString(locale === "en" ? "en-IN" : `${locale}-IN`, {
                    weekday: "short",
                    hour: "numeric",
                    minute: "2-digit",
                  }),
                  to: clockTime(locale, shift.ends_at),
                })}
              </T>
              {shiftOn ? (
                <T variant={online ? "muted" : "error"}>
                  {online ? t("rider.shifts.online", { time: t("rider.shifts.minutes", { count: shift.online_minutes }) }) : t("rider.shifts.goOnline")}
                </T>
              ) : null}
            </Card>
          </Pressable>
        ) : null}

        {overCash ? (
          <Notice>
            <T>{t("rider.cash.overLimitShort")}</T>
            <Button kind="link" title={t("rider.cash.open")} onPress={() => router.push("/cash")} />
          </Notice>
        ) : null}

        {home.data?.level && !needsDocs ? (
          <Pressable accessibilityRole="button" onPress={() => router.push("/level")}>
            <Card>
              <View style={styles.row}>
                <LevelBadge level={home.data.level} label={t("rider.level.home", { level: t(`rider.level.${home.data.level}`) })} />
                <T style={[styles.flex, styles.levelHint]}>{`${home.data.level === "gold" ? t("rider.level.homeTop") : t("rider.level.homeHint")} ›`}</T>
              </View>
            </Card>
          </Pressable>
        ) : null}

        {(incentives.data?.length ?? 0) > 0 ? (
          <Card>
            <T variant="muted">{t("rider.bonus.title")}</T>
            {incentives.data?.map((b) => (
              <View key={b.id} style={styles.bonus}>
                <View style={styles.row}>
                  <T style={styles.flex}>{b.title}</T>
                  <T style={styles.bonusAmount}>+{money(b.bonus_paise)}</T>
                </View>
                <Progress value={(b.trips_done ?? 0) / b.trips_target} label={b.title} />
                <T variant="muted">
                  {b.earned
                    ? t("rider.bonus.earned")
                    : t("rider.bonus.progress", { done: b.trips_done ?? 0, target: b.trips_target, left: b.trips_target - (b.trips_done ?? 0) })}
                </T>
                {b.level_extra_paise ? <T variant="muted">{t("rider.bonus.level", { amount: money(b.level_extra_paise) })}</T> : null}
              </View>
            ))}
          </Card>
        ) : null}

        <Card>
          <T variant="muted">{t("rider.today.title")}</T>
          <View style={styles.row}>
            <View style={styles.flex}>
              <T style={styles.big}>{money(home.data?.today_payout_paise ?? 0)}</T>
              <T variant="muted">{t("rider.today.earned")}</T>
            </View>
            <View style={styles.flex}>
              <T style={styles.big}>{home.data?.today_trips ?? 0}</T>
              <T variant="muted">{t("rider.today.trips")}</T>
            </View>
          </View>
          {(home.data?.today_tips_paise ?? 0) + (home.data?.today_bonus_paise ?? 0) > 0 ? (
            <T variant="muted">{t("rider.today.extra", { tips: money(home.data?.today_tips_paise ?? 0), bonus: money(home.data?.today_bonus_paise ?? 0) })}</T>
          ) : null}
          {(home.data?.cash_paise ?? 0) > 0 ? (
            <View style={styles.cashLine}>
              <T variant="muted">
                {t("rider.cash.holdingShort", { amount: money(home.data?.cash_paise ?? 0), limit: money(home.data?.cash_limit_paise ?? 0) })}
              </T>
              <Progress value={(home.data?.cash_paise ?? 0) / (home.data?.cash_limit_paise || 1)} warn={overCash} label={t("rider.cash.title")} />
            </View>
          ) : null}
          <Button kind="link" title={t("rider.earnings.open")} onPress={() => router.push("/earnings")} />
        </Card>

        {!needsDocs ? <Button kind="outline" title={t("rider.shifts.open")} onPress={() => router.push("/shifts")} /> : null}
        <View style={styles.row}>
          <View style={styles.flex}>
            <Button kind="outline" title={t("rider.cash.open")} onPress={() => router.push("/cash")} />
          </View>
          <View style={styles.flex}>
            <Button kind="outline" title={t("rider.help.open")} onPress={() => router.push("/help")} />
          </View>
        </View>
        {!needsDocs ? <Button kind="link" title={t("rider.docs.mine")} onPress={() => router.push("/documents")} /> : null}
        <SOSButton />

        <Button kind="link" title={t("auth.logout")} onPress={() => void signOut()} />
      </ScrollView>
    </Screen>
  );
}

const styles = StyleSheet.create({
  body: { gap: space.md, paddingVertical: space.md },
  header: { flexDirection: "row", justifyContent: "space-between", alignItems: "center", gap: space.sm, flexWrap: "wrap" },
  flex: { flex: 1 },
  flex2: { flex: 2 },
  row: { flexDirection: "row", gap: space.sm, alignItems: "center" },
  toggle: { flexDirection: "row", alignItems: "center", gap: space.md, padding: space.lg, borderRadius: radius.lg, minHeight: 96 },
  toggleOff: { backgroundColor: colors.surface, borderWidth: 1.5, borderColor: colors.border },
  toggleOn: { backgroundColor: colors.brand },
  knob: { width: 28, height: 28, borderRadius: 14, backgroundColor: colors.textMuted },
  knobOn: { backgroundColor: "#fff" },
  toggleTitle: { fontSize: 22, fontWeight: "600" },
  toggleHintOn: { color: "#fff" },
  notice: { backgroundColor: "#FFF4D6", borderRadius: radius.md, padding: space.md, gap: space.xs },
  offerTop: { flexDirection: "row", justifyContent: "space-between", alignItems: "center" },
  payout: { fontSize: 30, fontWeight: "700" },
  levelHint: { textAlign: "right", color: colors.brandDark },
  strong: { fontWeight: "700" },
  extra: { color: colors.brandDark, fontWeight: "600" },
  added: { fontSize: 20, fontWeight: "700" },
  timer: {
    minWidth: 56,
    height: 40,
    borderRadius: 20,
    backgroundColor: colors.surface,
    alignItems: "center",
    justifyContent: "center",
    paddingHorizontal: space.sm,
  },
  timerLow: { backgroundColor: "#FDE2E2" },
  timerText: { fontSize: 18, fontWeight: "600" },
  big: { fontSize: 24, fontWeight: "600" },
  bonus: { gap: space.xs },
  bonusAmount: { fontWeight: "700" },
  cashLine: { gap: space.xs },
});
