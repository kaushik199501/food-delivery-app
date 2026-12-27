import type { MenuItem } from "@fd/api-client";
import { formatMoney, formatOpensAt } from "@fd/i18n";
import { useQuery } from "@tanstack/react-query";
import { router, useLocalSearchParams } from "expo-router";
import { ActivityIndicator, Alert, SectionList, StyleSheet, View } from "react-native";

import { CartBar, QtyStepper, VegMark } from "@/components/food";
import { Button, Screen, T } from "@/components/ui";
import { cartRules, useCart } from "@/lib/cart";
import { useI18n } from "@/lib/i18n";
import { api } from "@/lib/session";
import { colors, fontFamily, fontSize, space } from "@/lib/theme";

/** One restaurant: header facts, then the menu by category with add buttons. */
export default function RestaurantScreen() {
  const { id = "" } = useLocalSearchParams<{ id: string }>();
  const { t, locale } = useI18n();
  const cart = useCart();

  const page = useQuery({
    queryKey: ["restaurant", id],
    queryFn: async () => {
      const { data, error } = await api.catalog.GET("/v1/restaurants/{id}", { params: { path: { id } } });
      if (error) throw new Error(error.error.message);
      return data;
    },
    staleTime: 5 * 60_000, // menus change rarely; the server caches them too
  });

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

  const { restaurant: r, menu, open } = page.data;
  const closedByHours = !open.open_now;
  const closed = !r.is_accepting_orders || closedByHours;

  function add(item: MenuItem) {
    const doAdd = () =>
      cart.add({ id: r.id, name: r.name }, { itemId: item.id, name: item.name, pricePaise: item.price_paise, isVeg: item.is_veg });
    if (cartRules.needsReplace(cart, r.id)) {
      Alert.alert(t("cart.replaceTitle"), t("cart.replaceBody", { restaurant: cart.restaurant?.name ?? "" }), [
        { text: t("common.cancel"), style: "cancel" },
        { text: t("common.continue"), onPress: doAdd },
      ]);
    } else {
      doAdd();
    }
  }

  return (
    <Screen>
      <SectionList
        sections={menu.map((c) => ({ title: c.name, data: c.items }))}
        keyExtractor={(i) => i.id}
        stickySectionHeadersEnabled
        ListHeaderComponent={
          <View style={styles.header}>
            <Button kind="link" title={`‹ ${t("common.back")}`} onPress={() => router.back()} />
            <T variant="title" accessibilityRole="header">
              {r.name}
            </T>
            <T variant="muted">
              {r.cuisines.join(", ")} · {r.area}
            </T>
            <T variant="muted">
              {r.rating > 0 ? `${r.rating.toFixed(1)} ★ · ` : ""}
              {t("restaurant.costForTwo", { amount: formatMoney(locale, r.avg_cost_for_two_paise) })}
            </T>
            {closedByHours ? (
              <View style={styles.closedBox} accessibilityLiveRegion="polite">
                <T style={{ fontFamily: fontFamily(locale, "semibold") }}>
                  {t("open.closedNow")}
                  {open.opens_at ? ` · ${formatOpensAt(locale, open.opens_at)}` : ""}
                </T>
                <T variant="muted">{t("open.closedCantOrder")}</T>
              </View>
            ) : closed ? (
              <T variant="error">{t("restaurant.closed")}</T>
            ) : null}
          </View>
        }
        renderSectionHeader={({ section }) => (
          <View style={styles.section}>
            <T style={{ fontFamily: fontFamily(locale, "semibold"), fontSize: fontSize.lg }}>{section.title}</T>
          </View>
        )}
        renderItem={({ item }) => (
          <View style={styles.item}>
            <View style={styles.itemText}>
              <VegMark veg={item.is_veg} />
              <T style={{ fontFamily: fontFamily(locale, "semibold") }}>{item.name}</T>
              <T>{formatMoney(locale, item.price_paise)}</T>
              {item.description ? <T variant="muted">{item.description}</T> : null}
            </View>
            <QtyStepper
              qty={cartRules.quantityOf(cart, item.id)}
              onAdd={() => add(item)}
              onRemove={() => cart.remove(item.id)}
              disabled={closed || !item.is_available}
            />
          </View>
        )}
        contentContainerStyle={styles.pad}
        initialNumToRender={12}
      />
      <CartBar />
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
    gap: space.md,
    alignItems: "center",
    paddingVertical: space.md,
    borderBottomWidth: 1,
    borderBottomColor: colors.border,
  },
  itemText: { flex: 1, gap: 2 },
  pad: { paddingBottom: 96 },
});
