import { useQueryClient } from "@tanstack/react-query";
import * as Notifications from "expo-notifications";
import { Stack } from "expo-router";
import { useCallback, useEffect } from "react";

import { useI18n } from "@/lib/i18n";
import { useOutboxSync } from "@/lib/outbox";
import { openFromNotification, registerForPush } from "@/lib/push";

export default function AppLayout() {
  const qc = useQueryClient();
  const { locale } = useI18n();
  const tapped = Notifications.useLastNotificationResponse();
  // Queued deliveries and call attempts go out as soon as the phone is back online.
  const onSent = useCallback(() => void qc.invalidateQueries(), [qc]);
  useOutboxSync(onSent);

  // New delivery requests and messages reach the phone even when the app is closed.
  useEffect(() => {
    void registerForPush(locale);
  }, [locale]);

  useEffect(() => {
    if (tapped?.actionIdentifier === Notifications.DEFAULT_ACTION_IDENTIFIER) {
      openFromNotification(tapped.notification.request.content.data);
    }
  }, [tapped]);

  return <Stack screenOptions={{ headerShown: false }} />;
}
