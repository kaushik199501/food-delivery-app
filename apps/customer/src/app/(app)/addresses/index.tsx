import type { Address } from "@fd/api-client";
import { router, useLocalSearchParams } from "expo-router";
import { ActivityIndicator, Alert, FlatList, Pressable, StyleSheet, View } from "react-native";

import { Button, Screen, T } from "@/components/ui";
import { labelOf } from "@fd/customer-core/addresses";
import { chooseAddress, useAddresses, useDeleteAddress, useMakeDefault } from "@/lib/addresses";
import { useI18n } from "@/lib/i18n";
import { colors, fontFamily, radius, space } from "@/lib/theme";

/** Saved addresses. With ?pick=1 (from checkout) a tap chooses where this order goes. */
export default function AddressesScreen() {
  const { t, locale } = useI18n();
  const { pick } = useLocalSearchParams<{ pick?: string }>();
  const picking = pick === "1";
  const list = useAddresses();
  const remove = useDeleteAddress();
  const makeDefault = useMakeDefault();

  function confirmDelete(a: Address) {
    Alert.alert(t("address.deleteTitle"), a.text, [
      { text: t("common.cancel"), style: "cancel" },
      { text: t("address.delete"), style: "destructive", onPress: () => remove.mutate(a.id) },
    ]);
  }

  return (
    <Screen>
      <Button kind="link" title={`‹ ${t("common.back")}`} onPress={() => router.back()} />
      <T variant="title" accessibilityRole="header">
        {picking ? t("address.chooseTitle") : t("address.title")}
      </T>
      {list.isLoading ? (
        <ActivityIndicator style={styles.pad} />
      ) : (
        <FlatList
          data={list.data ?? []}
          keyExtractor={(a) => a.id}
          contentContainerStyle={styles.list}
          ListEmptyComponent={<T variant="muted">{t("address.none")}</T>}
          renderItem={({ item: a }) => (
            <Pressable
              accessibilityRole="button"
              accessibilityHint={picking ? t("address.pickHint") : t("address.editHint")}
              onPress={() => {
                if (picking) {
                  chooseAddress(a.id);
                  router.back();
                } else {
                  router.push({ pathname: "/addresses/edit", params: { id: a.id } });
                }
              }}
              style={({ pressed }) => [styles.card, pressed && styles.pressed]}
            >
              <View style={styles.row}>
                <T style={{ fontFamily: fontFamily(locale, "semibold") }}>{labelOf(t, a)}</T>
                {a.is_default ? <T style={styles.badge}>{t("address.default")}</T> : null}
              </View>
              <T variant="muted">{a.text}</T>
              <View style={styles.row}>
                <Button kind="link" title={t("address.edit")} onPress={() => router.push({ pathname: "/addresses/edit", params: { id: a.id } })} />
                {!a.is_default ? <Button kind="link" title={t("address.makeDefault")} onPress={() => makeDefault.mutate(a.id)} /> : null}
                <Button kind="link" title={t("address.delete")} onPress={() => confirmDelete(a)} />
              </View>
            </Pressable>
          )}
        />
      )}
      {remove.isError || makeDefault.isError ? <T variant="error">{t("common.error")}</T> : null}
      <View style={styles.footer}>
        <Button title={t("address.add")} onPress={() => router.push({ pathname: "/addresses/edit", params: picking ? { pick: "1" } : {} })} />
      </View>
    </Screen>
  );
}

const styles = StyleSheet.create({
  pad: { marginTop: space.lg },
  list: { gap: space.sm, paddingVertical: space.md },
  card: { borderWidth: 1, borderColor: colors.border, borderRadius: radius.md, padding: space.md, gap: space.xs },
  pressed: { backgroundColor: "#F6F6F6" },
  row: { flexDirection: "row", alignItems: "center", gap: space.md, flexWrap: "wrap" },
  badge: { color: colors.brandDark, backgroundColor: "#FDECEE", paddingHorizontal: space.sm, borderRadius: radius.sm, overflow: "hidden" },
  footer: { paddingVertical: space.sm },
});
