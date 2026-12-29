import type { Level } from "@fd/api-client";
import { useQuery } from "@tanstack/react-query";
import { router } from "expo-router";
import { RefreshControl, ScrollView, StyleSheet, View } from "react-native";

import { LevelBadge } from "@/components/LevelBadge";
import { Button, Card, Notice, Progress, Screen, T } from "@/components/ui";
import { useI18n } from "@/lib/i18n";
import { aimFor, goalRows, mayDrop, type GoalRow } from "@/lib/level";
import { api } from "@/lib/session";
import { colors, space } from "@/lib/theme";

/** The rider's level: their numbers next to the targets, what it gives, and how it works. */
export default function LevelScreen() {
  const { t, locale } = useI18n();
  const level = useQuery({
    queryKey: ["level"],
    queryFn: async () => {
      const { data, error } = await api.dispatch.GET("/v1/dispatch/rider/level");
      if (error || !data) throw new Error("level");
      return data;
    },
  });
  const l = level.data;
  const lang = locale === "en" ? "en-IN" : `${locale}-IN`;
  const name = (x: Level) => t(`rider.level.${x}`);
  const number = (n: number) => new Intl.NumberFormat(lang, { maximumFractionDigits: 1 }).format(n);
  const show = (r: GoalRow, n: number) => (r.key === "trips" ? number(n) : r.key === "rating" ? `${number(n)} ★` : `${number(n)}%`);

  return (
    <Screen>
      <ScrollView
        contentContainerStyle={styles.body}
        refreshControl={<RefreshControl refreshing={level.isRefetching} onRefresh={() => void level.refetch()} />}
      >
        <Button kind="link" title={`‹ ${t("common.back")}`} onPress={() => (router.canGoBack() ? router.back() : router.replace("/"))} />
        <T variant="title" accessibilityRole="header">
          {t("rider.level.title")}
        </T>
        {level.isLoading ? <T variant="muted">{t("common.wait")}</T> : null}
        {level.isError && !l ? <Button kind="outline" title={t("common.retry")} onPress={() => void level.refetch()} /> : null}
        {l ? (
          <>
            <Card accent>
              <T variant="muted">{t("rider.level.now")}</T>
              <LevelBadge level={l.level} label={name(l.level)} big />
              {l.level === "gold" ? <T variant="muted">{t("rider.level.top")}</T> : null}
            </Card>
            {mayDrop(l) ? (
              <Notice>
                <T>
                  {t("rider.level.drop", {
                    level: name(l.heading),
                    date: new Date(`${l.review_on}T00:00:00`).toLocaleDateString(lang, { weekday: "long", day: "numeric", month: "short" }),
                  })}
                </T>
              </Notice>
            ) : null}
            {/* A level about to be lost shows its own targets; otherwise the next one up. */}
            <Goals
              title={
                mayDrop(l) || l.level === "gold"
                  ? t("rider.level.toKeep", { level: name(l.level) })
                  : t("rider.level.toReach", { level: name(aimFor(l.level)) })
              }
              rows={goalRows(l.stats, l[mayDrop(l) && l.level === "silver" ? "silver" : aimFor(l.level)])}
              show={show}
            />
            <Card>
              <T style={styles.strong}>{t("rider.level.gives")}</T>
              <View style={styles.perk}>
                <LevelBadge level="bronze" label={name("bronze")} />
                <T>{t("rider.level.base")}</T>
              </View>
              {(["silver", "gold"] as const).map((x) => (
                <View key={x} style={styles.perk}>
                  <LevelBadge level={x} label={name(x)} />
                  {l[x].early_days > 0 ? <T>{t("rider.level.early", { hours: l[x].early_days * 24 })}</T> : null}
                  {l[x].bonus_pct > 0 ? <T>{t("rider.level.bonus", { pct: l[x].bonus_pct })}</T> : null}
                </View>
              ))}
            </Card>
            <Card>
              <T style={styles.strong}>{t("rider.level.howTitle")}</T>
              <T>{t("rider.level.how1", { days: l.days })}</T>
              <T>{t("rider.level.how2")}</T>
              <T>{t("rider.level.how2b")}</T>
              <T>{t("rider.level.how3")}</T>
              <T>{t("rider.level.how4")}</T>
            </Card>
          </>
        ) : null}
      </ScrollView>
    </Screen>
  );
}

function Goals({ title, rows, show }: { title: string; rows: GoalRow[]; show: (r: GoalRow, n: number) => string }) {
  const { t } = useI18n();
  return (
    <Card>
      <T style={styles.strong}>{title}</T>
      {rows.map((r) => (
        <View key={r.key} style={styles.goal}>
          <View style={styles.row}>
            <T style={styles.flex}>{t(`rider.level.${r.key}`)}</T>
            {r.value !== undefined ? <T style={[styles.strong, r.met && styles.met]}>{`${show(r, r.value)}${r.met ? " ✓" : ""}`}</T> : null}
          </View>
          {r.value !== undefined ? <Progress value={r.target > 0 ? r.value / r.target : 1} warn={!r.met} label={t(`rider.level.${r.key}`)} /> : null}
          <T variant="muted">{r.value === undefined ? t("rider.level.tooNew") : t("rider.level.target", { target: show(r, r.target) })}</T>
        </View>
      ))}
    </Card>
  );
}

const styles = StyleSheet.create({
  body: { gap: space.md, paddingBottom: space.xl },
  row: { flexDirection: "row", alignItems: "center", gap: space.sm },
  flex: { flex: 1 },
  strong: { fontWeight: "700" },
  met: { color: colors.brandDark },
  goal: { gap: space.xs, paddingVertical: space.xs },
  perk: { gap: 2, paddingVertical: space.xs },
});
