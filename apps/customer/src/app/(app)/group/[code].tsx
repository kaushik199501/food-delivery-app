import type { Group, GroupPerson } from "@fd/api-client";
import { errorKey } from "@fd/customer-core/errors";
import { isOpenStatus, slotText, statusKey } from "@fd/customer-core/orderKinds";
import { clockTime } from "@fd/customer-core/delays";
import { formatMoney } from "@fd/i18n";
import { router, useLocalSearchParams } from "expo-router";
import { type ReactNode, useState } from "react";
import { ActivityIndicator, Alert, ScrollView, Share, StyleSheet, View } from "react-native";

import { QtyStepper, VegMark } from "@/components/food";
import { Button, Field, Screen, T } from "@/components/ui";
import { useCart } from "@/lib/cart";
import { type Refused, useGroup, useGroupActions, useGroupLive, useGroupProblem, useMyName } from "@/lib/group";
import { useI18n } from "@/lib/i18n";
import { colors, fontFamily, radius, space } from "@/lib/theme";

const openMenu = (g: Group) => router.push({ pathname: "/restaurant/[id]", params: { id: g.restaurant_id } });

/** A shared cart: join it, see who picked what, and for the host, lock it and pay. */
export default function GroupScreen() {
  const { code = "" } = useLocalSearchParams<{ code: string }>();
  const { t } = useI18n();
  const group = useGroup(code);
  const inCart = useCart((s) => s.group);
  useGroupLive(inCart === code ? undefined : code); // the cart's own group is followed already
  const g = group.data;
  let body: ReactNode;
  if (!g) {
    if (group.isPending) body = <ActivityIndicator style={styles.loader} color={colors.brand} />;
    else if ((group.error as Refused | null)?.body?.error.code === "group_not_found") body = <T>{t("group.gone")}</T>;
    else body = <Button kind="link" title={t("common.retry")} onPress={() => void group.refetch()} />;
  } else if (g.status === "cancelled" || g.status === "expired" || (!g.joined && g.status === "ordered")) {
    body = (
      <>
        <T>{t(g.status === "cancelled" ? "group.cancelled" : "group.gone")}</T>
        <Button title={g.restaurant_name} onPress={() => openMenu(g)} />
      </>
    );
  } else if (!g.joined) body = <Invitation g={g} />;
  else body = g.order ? <Ordered g={g} order={g.order} /> : <Together g={g} />;
  return (
    <Screen>
      <ScrollView contentContainerStyle={styles.body} keyboardShouldPersistTaps="handled">
        <Button kind="link" title={`‹ ${t("common.back")}`} onPress={() => (router.canGoBack() ? router.back() : router.replace("/"))} />
        {body}
      </ScrollView>
    </Screen>
  );
}

function Problem({ error }: { error: Error | null }) {
  const { t } = useI18n();
  return error ? (
    <T variant="error" accessibilityLiveRegion="polite">
      {t(errorKey((error as Refused).body))}
    </T>
  ) : null;
}

function Invitation({ g }: { g: Group }) {
  const { t } = useI18n();
  const mine = useMyName().data;
  const hasCart = useCart((s) => s.items.length > 0);
  const act = useGroupActions(g.code);
  const [typed, setName] = useState<string | null>(null);
  const [tried, setTried] = useState(false);
  const name = typed ?? mine ?? "";
  if (g.status === "locked") return <T>{t("group.locked")}</T>;
  return (
    <>
      <T variant="title" accessibilityRole="header">
        {t("group.inviteTitle", { name: g.host_name, restaurant: g.restaurant_name })}
      </T>
      <T>{t("group.inviteBody", { name: g.host_name })}</T>
      <Field label={t("group.yourName")} value={name} maxLength={40} onChangeText={setName} error={tried && !name.trim() ? t("group.nameNeeded") : null} />
      {hasCart ? <T variant="muted">{t("group.joinReplaces")}</T> : null}
      <Problem error={act.error} />
      <Button
        title={t("group.join")}
        loading={act.isPending}
        onPress={() => {
          setTried(true);
          // A callback given to mutate() is dropped once joining swaps this form for the group.
          if (name.trim()) act.mutateAsync({ do: "join", name }).then(() => openMenu(g), () => undefined);
        }}
      />
    </>
  );
}

function Together({ g }: { g: Group }) {
  const { t, locale } = useI18n();
  const act = useGroupActions(g.code);
  const refused = useGroupProblem((s) => s.error);
  const semibold = { fontFamily: fontFamily(locale, "semibold") };
  const me = g.people.find((p) => p.is_me)!;
  const open = g.status === "open";
  const waiting = g.people.filter((p) => !p.done && !p.is_me);
  const leaveText = t(g.is_host ? "group.cancel" : "group.leave");
  const pay = () => router.push({ pathname: "/cart", params: { group: g.code } });
  return (
    <>
      <T variant="title" accessibilityRole="header">
        {t("group.title")}
      </T>
      <T variant="muted">{g.restaurant_name}</T>
      {open ? null : <T style={styles.notice}>{g.is_host ? t("group.lockHint") : t("group.hostPaying", { name: g.host_name })}</T>}
      {refused ? <T variant="error">{t(errorKey(refused))}</T> : null}
      {open ? (
        <View style={styles.box}>
          {g.is_host ? <T>{t("group.startHint")}</T> : null}
          <Button
            title={t("group.share")}
            onPress={() => void Share.share({ message: t("group.shareText", { restaurant: g.restaurant_name, url: g.url }) }).catch(() => undefined)}
          />
        </View>
      ) : null}
      <View style={styles.box}>
        <T style={semibold}>{t("group.you", { name: me.name })}</T>
        {open ? <MyDishes /> : <Dishes p={me} />}
        {open ? <Button kind="link" title={t("group.addDishes")} onPress={() => openMenu(g)} /> : null}
        {open && !g.is_host ? (
          <Button kind={me.done ? "link" : "primary"} title={t(me.done ? "group.notDone" : "group.done")} onPress={() => act.mutate({ do: "done", done: !me.done })} />
        ) : null}
        {me.done && open && !g.is_host ? <T variant="muted">{t("group.hostWaiting", { name: g.host_name })}</T> : null}
      </View>
      {g.people
        .filter((p) => !p.is_me)
        .map((p) => (
          <View key={p.id} style={styles.box}>
            <View style={styles.row}>
              <T style={[styles.flex, semibold]}>{p.name}</T>
              <T style={p.done || p.is_host ? styles.good : styles.muted}>{t(p.is_host ? "group.host" : p.done ? "group.ready" : "group.choosing")}</T>
            </View>
            <Dishes p={p} />
            {g.is_host ? <Button kind="link" title={t("group.remove", { name: p.name })} onPress={() => act.mutate({ do: "leave", person: p.id })} /> : null}
          </View>
        ))}
      <View style={styles.row}>
        <T style={[styles.flex, semibold]}>{t("cart.itemTotal")}</T>
        <T style={semibold}>{formatMoney(locale, g.items_total_paise)}</T>
      </View>
      {g.is_host && open ? (
        <>
          {waiting.length ? <T variant="muted">{t("group.waitingFor", { names: waiting.map((p) => p.name).join(", ") })}</T> : null}
          <Button
            title={t("group.lock")}
            loading={act.isPending && act.variables?.do === "lock"}
            disabled={!g.items_total_paise}
            onPress={() => act.mutate({ do: "lock", locked: true }, { onSuccess: pay })}
          />
          <T variant="muted">{t("group.lockHint")}</T>
        </>
      ) : g.is_host ? (
        <>
          <Button title={t("group.toPayment")} onPress={pay} />
          <Button kind="link" title={t("group.reopen")} onPress={() => act.mutate({ do: "lock", locked: false })} />
        </>
      ) : null}
      <Problem error={act.error} />
      {g.is_host || open ? (
        <Button
          kind="link"
          title={leaveText}
          onPress={() =>
            Alert.alert(leaveText, undefined, [
              { text: t("common.back"), style: "cancel" },
              { text: leaveText, style: "destructive", onPress: () => act.mutate(g.is_host ? { do: "cancel" } : { do: "leave", person: me.id }) },
            ])
          }
        />
      ) : null}
    </>
  );
}

/** My own dishes change right here; the server follows. */
function MyDishes() {
  const { t, locale } = useI18n();
  const cart = useCart();
  if (!cart.items.length) return <T variant="muted">{t("group.nothing")}</T>;
  return cart.items.map((i) => (
    <View key={i.key} style={styles.row}>
      <VegMark veg={i.isVeg} />
      <View style={styles.flex}>
        <T>{i.name}</T>
        {i.options ? <T variant="muted">{i.options}</T> : null}
      </View>
      <QtyStepper qty={i.quantity} onAdd={() => cart.increment(i.key)} onRemove={() => cart.remove(i.key)} />
      <T>{formatMoney(locale, i.pricePaise * i.quantity)}</T>
    </View>
  ));
}

function Dishes({ p }: { p: GroupPerson }) {
  const { t, locale } = useI18n();
  if (!p.lines.length) return <T variant="muted">{t("group.nothing")}</T>;
  return p.lines.map((l, n) => (
    <View key={n} style={styles.row}>
      <VegMark veg={l.is_veg} />
      <View style={styles.flex}>
        <T>
          {l.quantity} × {l.name}
        </T>
        {l.options ? <T variant="muted">{l.options}</T> : null}
      </View>
      <T>{formatMoney(locale, l.unit_price_paise * l.quantity)}</T>
    </View>
  ));
}

function Ordered({ g, order: o }: { g: Group; order: NonNullable<Group["order"]> }) {
  const { t, locale } = useI18n();
  const semibold = { fontFamily: fontFamily(locale, "semibold") };
  const open = isOpenStatus(o.status);
  const paying = o.status === "awaiting_payment" && !g.is_host;
  return (
    <>
      <T variant="muted">
        {t("group.title")} · {g.restaurant_name}
      </T>
      <T variant="title" accessibilityRole="header" accessibilityLiveRegion="polite">
        {paying ? t("group.hostPaying", { name: g.host_name }) : t(statusKey(o.status, o.fulfilment))}
      </T>
      {open && o.scheduled_for ? (
        <T style={semibold}>{slotText(t, locale, o.scheduled_for)}</T>
      ) : open && o.arrive_by && o.status !== "awaiting_payment" ? (
        <T style={semibold}>{t(o.fulfilment === "pickup" ? "how.readyBy" : "order.arriveBy", { time: clockTime(locale, o.arrive_by) })}</T>
      ) : null}
      {o.id ? <Button title={t("group.openOrder")} onPress={() => router.push({ pathname: "/order/[id]", params: { id: o.id! } })} /> : null}
      <T style={semibold}>{t("group.split")}</T>
      {g.people
        .filter((p) => p.lines.length)
        .map((p) => (
          <View key={p.id} style={styles.box}>
            <View style={styles.row}>
              <T style={[styles.flex, semibold]}>{p.is_me ? t("group.you", { name: p.name }) : p.name}</T>
              <T style={semibold}>{formatMoney(locale, p.share_paise ?? p.items_paise)}</T>
            </View>
            <Dishes p={p} />
          </View>
        ))}
      <View style={styles.row}>
        <T style={[styles.flex, semibold]}>{t("cart.toPay")}</T>
        <T style={semibold}>{formatMoney(locale, o.total_paise)}</T>
      </View>
      <T variant="muted">{t("group.splitHint")}</T>
    </>
  );
}

const styles = StyleSheet.create({
  flex: { flex: 1 },
  loader: { marginTop: space.xl },
  body: { gap: space.md, paddingBottom: space.xl },
  box: { borderWidth: 1, borderColor: colors.border, borderRadius: radius.md, padding: space.md, gap: space.sm },
  row: { flexDirection: "row", alignItems: "center", gap: space.sm },
  notice: { backgroundColor: "#FFF4E5", borderRadius: radius.md, padding: space.md },
  good: { color: colors.success },
  muted: { color: colors.textMuted },
});
