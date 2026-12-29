import type { Share as BillShare } from "@fd/api-client";
import { cartRules } from "@fd/customer-core/cart";
import { errorKey } from "@fd/customer-core/errors";
import { isLiveGroup } from "@fd/customer-core/group";
import { formatMoney } from "@fd/i18n";
import { useMutation } from "@tanstack/react-query";
import { router } from "expo-router";
import { StyleSheet, View } from "react-native";

import { Button, T } from "@/components/ui";
import { useCart } from "@/lib/cart";
import { type Refused, useEnterGroup, useGroup, useGroupProblem, useMyName } from "@/lib/group";
import { useI18n } from "@/lib/i18n";
import { api } from "@/lib/session";
import { colors, fontFamily, radius, space } from "@/lib/theme";

/** Turns your cart at a restaurant into one that others can join. */
export function StartGroup({ restaurantId }: { restaurantId: string }) {
  const { t } = useI18n();
  const mine = useMyName();
  const enter = useEnterGroup();
  const start = useMutation({
    mutationFn: async () => {
      const name = mine.data ?? (await mine.refetch()).data;
      const cart = useCart.getState();
      const lines = cart.restaurant?.id === restaurantId ? cartRules.toLines(cart) : [];
      const { data, error } = await api.orders.POST("/v1/groups", { body: { restaurant_id: restaurantId, name: name || t("group.host"), lines } });
      if (error) throw Object.assign(new Error(error.error.message), { body: error });
      return data;
    },
    onSuccess: (g) => {
      enter(g);
      router.push({ pathname: "/group/[code]", params: { code: g.code } });
    },
  });
  return (
    <View>
      <Button kind="link" title={t("group.start")} loading={start.isPending} onPress={() => start.mutate()} />
      <T variant="muted">{t("group.startHint")}</T>
      {start.isError ? <T variant="error">{t(errorKey((start.error as Refused).body))}</T> : null}
    </View>
  );
}

/** On the menu: which group these dishes are for, and the way back to it. */
export function GroupNotice({ restaurantId }: { restaurantId: string }) {
  const { t, locale } = useI18n();
  const g = useGroup(useCart((s) => s.group)).data;
  const refused = useGroupProblem((s) => s.error);
  if (!g || g.restaurant_id !== restaurantId || !isLiveGroup(g)) return null;
  return (
    <View style={styles.notice} accessibilityLiveRegion="polite">
      <T style={{ fontFamily: fontFamily(locale, "semibold") }}>{g.is_host ? t("group.title") : t("group.bar", { name: g.host_name })}</T>
      {refused || g.status === "locked" ? <T variant="error">{t(refused ? errorKey(refused) : "group.locked")}</T> : null}
      <Button kind="link" title={t("group.see")} onPress={() => router.push({ pathname: "/group/[code]", params: { code: g.code } })} />
    </View>
  );
}

/** Each person's part of the bill. */
export function Split({ shares }: { shares: BillShare[] }) {
  const { t, locale } = useI18n();
  return (
    <View style={styles.split}>
      <T style={{ fontFamily: fontFamily(locale, "semibold") }}>{t("group.split")}</T>
      {shares.map((s, n) => (
        <View key={n} style={styles.row}>
          <T style={styles.flex}>{s.name}</T>
          <T>{formatMoney(locale, s.share_paise)}</T>
        </View>
      ))}
      <T variant="muted">{t("group.splitHint")}</T>
    </View>
  );
}

const styles = StyleSheet.create({
  flex: { flex: 1 },
  notice: { backgroundColor: "#FFF4E5", borderRadius: radius.md, padding: space.md, gap: space.xs, marginTop: space.sm },
  split: { gap: space.xs, borderTopWidth: 1, borderTopColor: colors.border, paddingTop: space.sm },
  row: { flexDirection: "row", gap: space.sm },
});
