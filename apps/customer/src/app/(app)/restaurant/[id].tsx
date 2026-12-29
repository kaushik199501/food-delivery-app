import type { DietFilter, MenuCategory, MenuItem } from "@fd/api-client";
import { formatMoney, formatOpensAt } from "@fd/i18n";
import { useQuery } from "@tanstack/react-query";
import { router, useLocalSearchParams } from "expo-router";
import { useEffect, useMemo, useRef, useState } from "react";
import { ActivityIndicator, Alert, Image, SectionList, StyleSheet, View } from "react-native";

import { CustomiseSheet } from "@/components/CustomiseSheet";
import { DietChips } from "@/components/DietChips";
import { CartBar, DishMarks, QtyStepper, VegMark } from "@/components/food";
import { PartyLink } from "@/components/PartyLink";
import { GroupNotice, StartGroup } from "@/components/Group";
import { Heart } from "@/components/Heart";
import { OfferStrip } from "@/components/RestaurantCard";
import { Button, Screen, T } from "@/components/ui";
import { cartRules, type NewLine } from "@fd/customer-core/cart";
import { useCart } from "@/lib/cart";
import { fitsAll, usefulDiets } from "@fd/customer-core/diet";
import { needsSheet } from "@fd/customer-core/customise";
import { useI18n } from "@/lib/i18n";
import { api } from "@/lib/session";
import { colors, fontFamily, fontSize, space } from "@/lib/theme";

type Section = { title: string; serves: MenuCategory["serves"]; servedNow: boolean; data: MenuItem[] };

/** One restaurant: header facts, then the menu by category with add buttons. */
export default function RestaurantScreen() {
  const { id = "", dish } = useLocalSearchParams<{ id: string; dish?: string }>();
  const listRef = useRef<SectionList<MenuItem, Section>>(null);
  const { t, locale } = useI18n();
  const cart = useCart();
  const [customising, setCustomising] = useState<MenuItem | null>(null);

  const page = useQuery({
    queryKey: ["restaurant", id],
    queryFn: async () => {
      const { data, error } = await api.catalog.GET("/v1/restaurants/{id}", { params: { path: { id } } });
      if (error) throw new Error(error.error.message);
      return data;
    },
    staleTime: 5 * 60_000, // menus change rarely; the server caches them too
  });

  // Opened from search: scroll to that dish once the menu is here.
  const [diets, setDiets] = useState<DietFilter[]>([]);
  const choices = useMemo(() => usefulDiets((page.data?.menu ?? []).flatMap((c) => c.items)), [page.data]);
  const sections: Section[] = (page.data?.menu ?? [])
    .map((c) => ({ title: c.name, serves: c.serves, servedNow: c.served_now, data: c.items.filter((i) => fitsAll(i, diets)) }))
    .filter((c) => c.data.length > 0);
  useEffect(() => {
    if (!dish || !sections.length) return;
    const sectionIndex = sections.findIndex((s) => s.data.some((i) => i.id === dish));
    if (sectionIndex < 0) return;
    const itemIndex = sections[sectionIndex]!.data.findIndex((i) => i.id === dish);
    const go = () => listRef.current?.scrollToLocation({ sectionIndex, itemIndex: itemIndex + 1, viewOffset: 80, animated: true });
    const timer = setTimeout(go, 300);
    return () => clearTimeout(timer);
  }, [dish, page.isSuccess]); // not when a filter changes the list

  // Counted once a day per person for the owner's insights (#47).
  const step = !page.isSuccess ? null : cart.restaurant?.id === id && cart.items.length ? "cart" : "menu";
  useEffect(() => {
    if (step) api.catalog.POST("/v1/restaurants/{id}/visits", { params: { path: { id } }, body: { step } }).catch(() => undefined);
  }, [id, step]);

  if (page.isPending) {
    return (
      <Screen>
        <ActivityIndicator style={styles.loader} size="large" color={colors.brand} />
      </Screen>
    );
  }
  if (page.isError || !page.data) {
    return (
      <Screen>
        <View style={styles.center}>
          <T>{t("common.error")}</T>
          <Button kind="link" title={t("common.retry")} onPress={() => page.refetch()} />
        </View>
      </Screen>
    );
  }

  const { restaurant: r, open } = page.data;
  const closedByHours = !open.open_now;
  const closed = !r.is_accepting_orders || closedByHours;

  function addLine(line: NewLine) {
    const doAdd = () => cart.add({ id: r.id, name: r.name }, line);
    if (cartRules.needsReplace(cart, r.id)) {
      Alert.alert(t("cart.replaceTitle"), t("cart.replaceBody", { restaurant: cart.restaurant?.name ?? "" }), [
        { text: t("common.cancel"), style: "cancel" },
        { text: t("common.continue"), onPress: doAdd },
      ]);
    } else {
      doAdd();
    }
  }

  // Dishes with sizes or add-ons open the sheet; "+" on one already in the
  // cart offers to repeat the last choice, like a waiter would ask.
  function add(item: MenuItem) {
    if (!needsSheet(item)) {
      addLine({ itemId: item.id, name: item.name, pricePaise: item.price_paise, isVeg: item.is_veg });
      return;
    }
    const lines = cartRules.linesOf(cart, item.id);
    const last = lines[lines.length - 1];
    if (!last) {
      setCustomising(item);
      return;
    }
    Alert.alert(t("pick.repeatTitle"), last.options, [
      { text: t("pick.newChoice"), onPress: () => setCustomising(item) },
      { text: t("pick.repeat"), onPress: () => cart.increment(last.key) },
    ]);
  }

  function remove(item: MenuItem) {
    const lines = cartRules.linesOf(cart, item.id);
    if (lines.length === 1) cart.remove(lines[0]!.key);
    else router.push("/cart"); // several choices: pick which one in the cart
  }

  return (
    <Screen>
      <SectionList
        ref={listRef}
        sections={sections}
        onScrollToIndexFailed={() => undefined}
        keyExtractor={(i) => i.id}
        stickySectionHeadersEnabled
        ListHeaderComponent={
          <View style={styles.header}>
            <Button kind="link" title={`‹ ${t("common.back")}`} onPress={() => router.back()} />
            <View style={styles.titleRow}>
              <T variant="title" accessibilityRole="header" style={styles.flex}>
                {r.name}
              </T>
              <Heart kind="restaurant" id={r.id} name={r.name} />
            </View>
            <T variant="muted">
              {r.cuisines.join(", ")} · {r.area}
            </T>
            <T variant="muted">{t("restaurant.costForTwo", { amount: formatMoney(locale, r.avg_cost_for_two_paise) })}</T>
            {r.rating > 0 ? (
              <Button
                kind="link"
                title={`${r.rating.toFixed(1)} ★ · ${t("reviews.count", { count: r.rating_count })} ›`}
                onPress={() => router.push({ pathname: "/reviews/[id]", params: { id: r.id, name: r.name } })}
              />
            ) : null}
            <OfferStrip id={r.id} />
            {cart.group ? <GroupNotice restaurantId={r.id} /> : <StartGroup restaurantId={r.id} />}
            <PartyLink restaurantId={r.id} />
            {r.busy_minutes > 0 && !closed ? (
              <View style={styles.closedBox} accessibilityLiveRegion="polite">
                <T>⏱ {t("delay.busy", { minutes: r.busy_minutes })}</T>
              </View>
            ) : null}
            {closedByHours ? (
              <View style={styles.closedBox} accessibilityLiveRegion="polite">
                <T style={{ fontFamily: fontFamily(locale, "semibold") }}>
                  {t("open.closedNow")}
                  {open.opens_at ? ` · ${formatOpensAt(locale, open.opens_at)}` : ""}
                </T>
                <T variant="muted">{t(r.is_accepting_orders ? "when.canPlan" : "open.closedCantOrder")}</T>
              </View>
            ) : closed ? (
              <T variant="error">{t("restaurant.closed")}</T>
            ) : null}
            {choices.length ? <DietChips value={diets} onChange={setDiets} choices={choices} /> : null}
          </View>
        }
        renderSectionHeader={({ section }) => (
          <View style={styles.section}>
            <T style={{ fontFamily: fontFamily(locale, "semibold"), fontSize: fontSize.lg }}>{section.title}</T>
            {section.serves && !section.servedNow ? (
              <T variant="muted">{t("dish.servedBetween", { from: section.serves.from, until: section.serves.until })}</T>
            ) : null}
          </View>
        )}
        renderItem={({ item }) => {
          const later = !item.served_now;
          // Closed by its hours: the dish can still be ordered for a later time.
          const planned = closedByHours && r.is_accepting_orders;
          return (
            <View style={[styles.item, item.id === dish && styles.found]}>
              <View style={styles.itemText}>
                <VegMark veg={item.is_veg} />
                <T style={{ fontFamily: fontFamily(locale, "semibold") }}>{item.name}</T>
                <T>
                  {item.variants.length ? `${t("dish.from")} ` : ""}
                  {formatMoney(locale, item.price_paise)}
                </T>
                <DishMarks item={item} />
                {item.description ? <T variant="muted">{item.description}</T> : null}
                {later && item.serves ? <T variant="muted">{t("dish.servedBetween", { from: item.serves.from, until: item.serves.until })}</T> : null}
              </View>
              <Heart kind="dish" id={item.id} name={item.name} />
              <View style={styles.side}>
                {/* Rows are virtualised, so photos below the fold load only when scrolled to. */}
                {item.image_url ? <Image source={{ uri: item.image_url }} style={styles.photo} accessibilityIgnoresInvertColors /> : null}
                <QtyStepper
                  qty={cartRules.quantityOf(cart, item.id)}
                  onAdd={() => add(item)}
                  onRemove={() => remove(item)}
                  disabled={!r.is_accepting_orders || !item.is_available || (later && !planned)}
                />
                {needsSheet(item) ? <T variant="muted" style={styles.small}>{t("pick.customisable")}</T> : null}
              </View>
            </View>
          );
        }}
        ListEmptyComponent={<T variant="muted">{t("web.menuEmpty")}</T>}
        contentContainerStyle={styles.pad}
        initialNumToRender={12}
      />
      <CartBar />
      <CustomiseSheet
        item={customising}
        onClose={() => setCustomising(null)}
        onAdd={(sum) => {
          const item = customising!;
          setCustomising(null);
          addLine({ itemId: item.id, name: item.name, pricePaise: sum.pricePaise, isVeg: sum.isVeg, variantId: sum.variantId, addonIds: sum.addonIds, options: sum.options });
        }}
      />
    </Screen>
  );
}

const styles = StyleSheet.create({
  closedBox: { backgroundColor: "#FFF7E6", borderColor: "#F5C56B", borderWidth: 1, borderRadius: 12, padding: 12, gap: 4 },
  loader: { marginTop: space.xl },
  center: { alignItems: "center", marginTop: space.xl, gap: space.sm },
  header: { gap: space.xs, paddingBottom: space.md },
  section: { backgroundColor: colors.background, paddingTop: space.lg, paddingBottom: space.sm },
  item: {
    flexDirection: "row",
    gap: space.sm,
    alignItems: "center",
    paddingVertical: space.md,
    borderBottomWidth: 1,
    borderBottomColor: colors.border,
  },
  flex: { flex: 1 },
  titleRow: { flexDirection: "row", alignItems: "center" },
  itemText: { flex: 1, gap: 2 },
  side: { alignItems: "center", gap: space.xs },
  found: { backgroundColor: "#FFF7E6", borderRadius: 8, paddingHorizontal: space.sm },
  photo: { width: 96, height: 80, borderRadius: 10, backgroundColor: colors.surface },
  small: { fontSize: 12 },
  pad: { paddingBottom: 96 },
});
