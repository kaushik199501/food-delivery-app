import * as Notifications from "expo-notifications";
import { Stack } from "expo-router";
import { useEffect } from "react";

import { GroupHost } from "@/lib/group";
import { useI18n } from "@/lib/i18n";
import { openFromNotification, registerForPush } from "@/lib/push";

export default function AppLayout() {
  const { locale } = useI18n();
  const tapped = Notifications.useLastNotificationResponse();

  // Register (or refresh the language of) this phone for order updates.
  useEffect(() => {
    void registerForPush(locale);
  }, [locale]);

  useEffect(() => {
    if (tapped?.actionIdentifier === Notifications.DEFAULT_ACTION_IDENTIFIER) {
      openFromNotification(tapped.notification.request.content.data);
    }
  }, [tapped]);

  return (
    <>
      <Stack screenOptions={{ headerShown: false }} />
      <GroupHost />
    </>
  );
}
