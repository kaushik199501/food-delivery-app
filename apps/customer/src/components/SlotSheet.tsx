import type { Fulfilment } from "@fd/api-client";
import { slotDays } from "@fd/customer-core/orderKinds";
import { useQuery } from "@tanstack/react-query";
import { useState } from "react";
import { ActivityIndicator, Modal, Pressable, ScrollView, StyleSheet, View } from "react-native";

import { Choice } from "@/components/Choice";
import { Button, T } from "@/components/ui";
import { useI18n } from "@/lib/i18n";
import { api } from "@/lib/session";
import { colors, radius, space } from "@/lib/theme";

/** Days on top, half-hour times under them. Picking a time closes it. */
export function SlotSheet({
  visible,
  restaurantId,
  at,
  fulfilment,
  value,
  onPick,
  onClose,
}: {
  visible: boolean;
  restaurantId: string;
  at: { lat: number; lng: number };
  fulfilment: Fulfilment;
  value?: string | null;
  onPick: (start: string) => void;
  onClose: () => void;
}) {
  const { t, locale } = useI18n();
  const pickup = fulfilment === "pickup";
  const slots = useQuery({
    queryKey: ["slots", restaurantId, pickup ? "pickup" : `${at.lat},${at.lng}`],
    enabled: visible,
    staleTime: 60_000,
    queryFn: async () => {
      const { data, error } = await api.catalog.GET("/v1/restaurants/{id}/slots", {
        params: { path: { id: restaurantId }, query: pickup ? { pickup: true } : { lat: at.lat, lng: at.lng } },
      });
      if (error) throw new Error(error.error.message);
      return data.slots;
    },
  });
  const days = slotDays(t, locale, slots.data ?? []);
  const [picked, setPicked] = useState<string | null>(null);
  const chosen = value ? new Date(value).getTime() : null;
  const isChosen = (start: string) => new Date(start).getTime() === chosen;
  const day = days.find((d) => d.key === picked) ?? days.find((d) => d.slots.some((s) => isChosen(s.start))) ?? days[0];

  return (
    <Modal visible={visible} transparent animationType="slide" onRequestClose={onClose}>
      <Pressable style={styles.scrim} onPress={onClose} accessibilityLabel={t("common.close")} />
      <View style={styles.sheet}>
        <T variant="title" accessibilityRole="header">
          {t("when.later")}
        </T>
        {slots.isPending ? (
          <ActivityIndicator color={colors.brand} />
        ) : slots.isError ? (
          <Button kind="link" title={t("common.retry")} onPress={() => void slots.refetch()} />
        ) : !day ? (
          <T>{t("when.none")}</T>
        ) : (
          <>
            <View style={styles.row} accessibilityRole="radiogroup" accessibilityLabel={t("when.day")}>
              {days.map((d) => (
                <Choice key={d.key} on={d.key === day.key} label={d.name} onPress={() => setPicked(d.key)} />
              ))}
            </View>
            <ScrollView contentContainerStyle={styles.row}>
              {day.slots.map((s) => (
                <Choice
                  key={s.start}
                  on={isChosen(s.start)}
                  label={s.label}
                  onPress={() => {
                    onPick(s.start);
                    onClose();
                  }}
                />
              ))}
            </ScrollView>
          </>
        )}
        <Button kind="link" title={t("common.close")} onPress={onClose} />
      </View>
    </Modal>
  );
}

const styles = StyleSheet.create({
  scrim: { flex: 1, backgroundColor: "rgba(0,0,0,0.35)" },
  sheet: {
    maxHeight: "75%",
    backgroundColor: colors.background,
    borderTopLeftRadius: radius.lg,
    borderTopRightRadius: radius.lg,
    padding: space.lg,
    gap: space.md,
  },
  row: { flexDirection: "row", flexWrap: "wrap", gap: space.sm },
});
