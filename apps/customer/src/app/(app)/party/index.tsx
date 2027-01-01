import { isLiveParty, partyWhen } from "@fd/customer-core/party";
import { useQuery } from "@tanstack/react-query";
import { router } from "expo-router";
import { ActivityIndicator, FlatList, Pressable, RefreshControl, StyleSheet, View } from "react-native";

import { Button, Screen, T } from "@/components/ui";
import { useI18n } from "@/lib/i18n";
import { api } from "@/lib/session";
import { colors, fontFamily, space } from "@/lib/theme";

/** Your party orders, newest event first. */
export default function PartiesScreen() {
  const { t, locale } = useI18n();
  const semibold = { fontFamily: fontFamily(locale, "semibold") };
  const parties = useQuery({
    queryKey: ["parties"],
    queryFn: async () => {
      const { data } = await api.orders.GET("/v1/parties");
      if (!data) throw new Error("parties");
      return data.parties;
    },
  });
  return (
    <Screen>
      <Button kind="link" title={`‹ ${t("common.back")}`} onPress={() => router.back()} />
      <T variant="title" accessibilityRole="header">
        {t("party.title")}
      </T>
      {parties.isPending ? (
        <ActivityIndicator color={colors.brand} />
      ) : !parties.data ? (
        <>
          <T variant="error">{t("common.error")}</T>
          <Button title={t("common.retry")} onPress={() => void parties.refetch()} />
        </>
      ) : (
        <FlatList
          data={parties.data}
          keyExtractor={(p) => p.id}
          refreshControl={<RefreshControl refreshing={parties.isRefetching} onRefresh={() => void parties.refetch()} />}
          ListEmptyComponent={<T variant="muted">{t("party.empty")}</T>}
          renderItem={({ item: p }) => (
            <Pressable accessibilityRole="button" style={styles.row} onPress={() => router.push({ pathname: "/party/[id]", params: { id: p.id } })}>
              <T style={semibold}>{p.restaurant_name}</T>
              <T>
                {partyWhen(locale, p.event_at)}, {t("party.people", { count: p.guests })}
              </T>
              <View>
                <T style={isLiveParty(p) ? styles.live : styles.over}>{t(`party.status.${p.status}`)}</T>
              </View>
            </Pressable>
          )}
        />
      )}
    </Screen>
  );
}

const styles = StyleSheet.create({
  row: { paddingVertical: space.md, borderBottomWidth: 1, borderColor: colors.border, gap: space.xs },
  live: { color: colors.success },
  over: { color: colors.textMuted },
});
