import { useMutation } from "@tanstack/react-query";
import * as Location from "expo-location";
import { router } from "expo-router";
import { useEffect, useRef } from "react";
import { Linking, ScrollView, StyleSheet } from "react-native";

import { Button, Card, Notice, Screen, T } from "@/components/ui";
import { config } from "@/lib/config";
import { useI18n } from "@/lib/i18n";
import { api } from "@/lib/session";
import { space } from "@/lib/theme";

/**
 * Opened by holding the SOS button. Sends the alert with the phone's
 * position at once, then offers the emergency number. Calling 112 never
 * waits for our server.
 */
export default function SOSScreen() {
  const { t } = useI18n();
  const sent = useRef(false);
  const raise = useMutation({
    mutationFn: async () => {
      const pos = await Location.getLastKnownPositionAsync().catch(() => null);
      const body = pos ? { lat: pos.coords.latitude, lng: pos.coords.longitude } : {};
      const { data, error } = await api.dispatch.POST("/v1/dispatch/rider/sos", { body });
      if (error || !data) throw new Error("sos");
      return data;
    },
    retry: 5,
  });
  useEffect(() => {
    if (sent.current) return;
    sent.current = true;
    raise.mutate();
  }, [raise]);

  return (
    <Screen>
      <ScrollView contentContainerStyle={styles.body}>
        <T variant="title" accessibilityRole="header" style={styles.title}>
          {t("rider.sos.title")}
        </T>
        <Button title={t("rider.sos.call112")} onPress={() => void Linking.openURL("tel:112")} />
        {raise.isSuccess ? (
          <Card accent>
            <T>✓ {t("rider.sos.sent")}</T>
          </Card>
        ) : raise.isError ? (
          <Notice tone="danger">
            <T>{t("rider.sos.failed")}</T>
            <Button kind="outline" title={t("common.retry")} onPress={() => raise.mutate()} />
          </Notice>
        ) : (
          <T>{t("rider.sos.sending")}</T>
        )}
        {config.supportPhone ? <Button kind="outline" title={t("rider.sos.callTeam")} onPress={() => void Linking.openURL(`tel:${config.supportPhone}`)} /> : null}
        <T variant="muted">{t("rider.sos.stay")}</T>
        <Button kind="link" title={t("rider.sos.safe")} onPress={() => (router.canGoBack() ? router.back() : router.replace("/"))} />
      </ScrollView>
    </Screen>
  );
}

const styles = StyleSheet.create({
  body: { gap: space.md, paddingVertical: space.lg },
  title: { color: "#B00020" },
});
