import type { Favourite, FavouriteList } from "@fd/api-client";
import { inList, saveList } from "@fd/customer-core/favourites";
import { formatMoney } from "@fd/i18n";
import { router } from "expo-router";
import { type ReactNode, useState } from "react";
import { ActivityIndicator, Alert, FlatList, KeyboardAvoidingView, Modal, Platform, Pressable, RefreshControl, ScrollView, StyleSheet, View } from "react-native";

import { CartBar, VegMark } from "@/components/food";
import { Heart } from "@/components/Heart";
import { openRestaurant, RestaurantCard } from "@/components/RestaurantCard";
import { Button, Field, Screen, T } from "@/components/ui";
import { useFavourites, useRefreshFavourites, useSetListed } from "@/lib/favourites";
import { useI18n } from "@/lib/i18n";
import { api } from "@/lib/session";
import { colors, fontFamily, radius, space, touch } from "@/lib/theme";

/** Saved restaurants and dishes, sorted into the customer's own collections. */
export default function Favourites() {
  const { t, locale } = useI18n();
  const q = useFavourites();
  const refresh = useRefreshFavourites();
  const [listId, setListId] = useState<string>();
  const [naming, setNaming] = useState<FavouriteList | "new" | null>(null);
  const [filing, setFiling] = useState<Favourite | null>(null);
  const semibold = { fontFamily: fontFamily(locale, "semibold") };

  const list = q.data?.lists.find((l) => l.id === listId);
  const shown = q.data ? inList(q.data, list) : [];
  // Restaurants first, then dishes.
  const rows = [...shown.filter((f) => !f.dish), ...shown.filter((f) => f.dish)];

  function askDelete(l: FavouriteList) {
    Alert.alert(t("fav.deleteList"), t("fav.deleteAsk", { name: l.name }), [
      { text: t("common.cancel"), style: "cancel" },
      {
        text: t("fav.deleteList"),
        style: "destructive",
        onPress: () => {
          void api.catalog
            .DELETE("/v1/favourites/lists/{id}", { params: { path: { id: l.id } } })
            .catch(() => ({ error: true }))
            .then((res) => (res.error ? Alert.alert(t("common.error")) : refresh()));
        },
      },
    ]);
  }

  return (
    <Screen>
      <Button kind="link" title={`‹ ${t("common.back")}`} onPress={() => router.back()} />
      <T variant="title" accessibilityRole="header">
        {t("fav.title")}
      </T>
      {q.isPending ? (
        <ActivityIndicator style={styles.loader} color={colors.brand} size="large" />
      ) : !q.data ? (
        <View style={styles.center}>
          <T>{t("common.error")}</T>
          <Button kind="link" title={t("common.retry")} onPress={() => void q.refetch()} />
        </View>
      ) : (
        <>
          {q.data.favourites.length || q.data.lists.length ? (
            <ScrollView horizontal showsHorizontalScrollIndicator={false} style={styles.chipRow} contentContainerStyle={styles.chips}>
              <Chip on={!list} onPress={() => setListId(undefined)}>{`${t("fav.all")} (${q.data.favourites.length})`}</Chip>
              {q.data.lists.map((l) => (
                <Chip key={l.id} on={list === l} onPress={() => setListId(l.id)}>{`${l.name} (${l.favourite_ids.length})`}</Chip>
              ))}
              <Chip onPress={() => setNaming("new")}>{`+ ${t("fav.newList")}`}</Chip>
            </ScrollView>
          ) : null}
          {list ? (
            <View style={styles.actions}>
              <Button kind="link" title={t("fav.rename")} onPress={() => setNaming(list)} />
              <Button kind="link" title={t("fav.deleteList")} onPress={() => askDelete(list)} />
            </View>
          ) : null}
          <FlatList
            data={rows}
            keyExtractor={(f) => f.id}
            refreshControl={<RefreshControl refreshing={q.isRefetching} onRefresh={() => void q.refetch()} />}
            ItemSeparatorComponent={() => <View style={styles.sep} />}
            ListEmptyComponent={
              list ? (
                <T variant="muted">{t("fav.listEmpty")}</T>
              ) : (
                <View style={styles.center}>
                  <T style={semibold}>{t("fav.empty")}</T>
                  <T variant="muted" style={styles.centerText}>
                    {t("fav.emptyHint")}
                  </T>
                  <Button title={t("fav.browse")} onPress={() => router.navigate("/")} />
                </View>
              )
            }
            renderItem={({ item: f }) => (
              <View>
                {f.dish ? (
                  <View style={styles.dish}>
                    <Pressable accessibilityRole="button" style={styles.flex} onPress={() => openRestaurant(f.restaurant.id, f.dish!.id)}>
                      <VegMark veg={f.dish.is_veg} />
                      <T style={semibold}>{f.dish.name}</T>
                      <T variant="muted">
                        {f.restaurant.name} · {formatMoney(locale, f.dish.price_paise)}
                      </T>
                      {f.dish.is_available ? null : <T variant="error">{t("restaurant.unavailable")}</T>}
                    </Pressable>
                    <Heart kind="dish" id={f.dish.id} name={f.dish.name} />
                  </View>
                ) : (
                  <RestaurantCard r={f.restaurant} />
                )}
                {f.delivers_here ? null : <T variant="error">{t("fav.notHere")}</T>}
                <Button kind="link" title={t("fav.addTo")} accessibilityLabel={`${t("fav.addTo")}: ${f.dish?.name ?? f.restaurant.name}`} onPress={() => setFiling(f)} />
              </View>
            )}
            contentContainerStyle={styles.pad}
          />
        </>
      )}
      <CartBar />
      {naming ? (
        <Sheet title={t(naming === "new" ? "fav.newList" : "fav.rename")} onClose={() => setNaming(null)}>
          <NameForm list={naming === "new" ? undefined : naming} onDone={() => setNaming(null)} />
        </Sheet>
      ) : null}
      {filing ? (
        <Sheet title={filing.dish?.name ?? filing.restaurant.name} onClose={() => setFiling(null)}>
          <FileIn favourite={filing} lists={q.data?.lists ?? []} />
          <Button title={t("fav.done")} onPress={() => setFiling(null)} />
        </Sheet>
      ) : null}
    </Screen>
  );
}

function Chip({ on, onPress, children }: { on?: boolean; onPress: () => void; children: string }) {
  return (
    <Pressable accessibilityRole="button" accessibilityState={{ selected: !!on }} onPress={onPress} style={[styles.chip, on && styles.chipOn]}>
      <T style={on ? styles.chipTextOn : undefined}>{children}</T>
    </Pressable>
  );
}

function Sheet({ title, onClose, children }: { title: string; onClose: () => void; children: ReactNode }) {
  const { t } = useI18n();
  return (
    <Modal visible transparent animationType="slide" onRequestClose={onClose}>
      <Pressable style={styles.scrim} onPress={onClose} accessibilityLabel={t("common.close")} />
      <KeyboardAvoidingView behavior={Platform.OS === "ios" ? "padding" : undefined} style={styles.sheet}>
        <T variant="title" accessibilityRole="header">
          {title}
        </T>
        {children}
      </KeyboardAvoidingView>
    </Modal>
  );
}

/** The name box, used to create a collection and to rename one. */
function NameForm({ list, onDone }: { list?: FavouriteList; onDone?: () => void }) {
  const { t } = useI18n();
  const refresh = useRefreshFavourites();
  const [name, setName] = useState(list?.name ?? "");
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<string | null>(null);
  async function save() {
    setBusy(true);
    setError(null);
    try {
      if ((await saveList(api, name.trim(), list?.id)) === "taken") setError(t("fav.nameTaken"));
      else {
        await refresh();
        setName("");
        onDone?.();
      }
    } catch {
      setError(t("common.error"));
    }
    setBusy(false);
  }
  return (
    <View style={styles.form}>
      <Field
        label={list ? t("fav.listName") : t("fav.newList")}
        placeholder={t("fav.listHint")}
        value={name}
        maxLength={40}
        onChangeText={setName}
        error={error}
        returnKeyType="done"
        onSubmitEditing={() => name.trim() && void save()}
      />
      <Button title={t("common.save")} loading={busy} disabled={!name.trim()} onPress={() => void save()} />
    </View>
  );
}

/** Which collections one favourite is in. */
function FileIn({ favourite, lists }: { favourite: Favourite; lists: FavouriteList[] }) {
  const { mutate } = useSetListed();
  return (
    <ScrollView keyboardShouldPersistTaps="handled" contentContainerStyle={styles.form}>
      {lists.map((l) => {
        const on = l.favourite_ids.includes(favourite.id);
        return (
          <Pressable
            key={l.id}
            accessibilityRole="checkbox"
            accessibilityState={{ checked: on }}
            style={styles.check}
            onPress={() => mutate({ list: l.id, favourite: favourite.id, on: !on })}
          >
            <T style={on ? styles.chipTextOn : undefined}>{on ? "☑" : "☐"}</T>
            <T style={styles.flex}>{l.name}</T>
          </Pressable>
        );
      })}
      <NameForm />
    </ScrollView>
  );
}

const styles = StyleSheet.create({
  flex: { flex: 1 },
  loader: { marginTop: space.xl },
  center: { alignItems: "center", marginTop: space.xl, gap: space.sm },
  centerText: { textAlign: "center" },
  chipRow: { flexGrow: 0 },
  chips: { gap: space.sm, paddingVertical: space.sm },
  chip: { minHeight: 40, justifyContent: "center", paddingHorizontal: space.md, borderRadius: radius.lg, borderWidth: 1, borderColor: colors.border },
  chipOn: { borderColor: colors.brand, backgroundColor: "#FDECEE" },
  chipTextOn: { color: colors.brandDark },
  actions: { flexDirection: "row", gap: space.lg },
  sep: { height: 1, backgroundColor: colors.border },
  dish: { flexDirection: "row", alignItems: "center", gap: space.sm, paddingTop: space.md },
  pad: { paddingBottom: 96 },
  scrim: { flex: 1, backgroundColor: "rgba(0,0,0,0.35)" },
  sheet: { maxHeight: "80%", backgroundColor: colors.background, borderTopLeftRadius: radius.lg, borderTopRightRadius: radius.lg, padding: space.lg, gap: space.md },
  form: { gap: space.md },
  check: { flexDirection: "row", alignItems: "center", gap: space.sm, minHeight: touch },
});
