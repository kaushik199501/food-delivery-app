import Constants from "expo-constants";
import * as Device from "expo-device";
import * as Notifications from "expo-notifications";
import { router } from "expo-router";
import * as SecureStore from "expo-secure-store";
import { Platform } from "react-native";

import { api, logout } from "./session";

const KEY = "push.token.v1";

// Show delivery requests and messages even while the app is open.
Notifications.setNotificationHandler({
  handleNotification: async () => ({ shouldShowBanner: true, shouldShowList: true, shouldPlaySound: true, shouldSetBadge: false }),
});

/**
 * Asks once for permission and tells the notification service where to
 * reach this phone. Quietly does nothing on emulators, without an EAS
 * project id, or when the person says no: the app works the same (new
 * requests still ring while it is open).
 */
export async function registerForPush(locale: string): Promise<void> {
  try {
    if (!Device.isDevice) return;
    if (Platform.OS === "android") {
      await Notifications.setNotificationChannelAsync("default", {
        name: "Delivery requests",
        importance: Notifications.AndroidImportance.HIGH,
      });
    }
    let { status } = await Notifications.getPermissionsAsync();
    if (status !== "granted") status = (await Notifications.requestPermissionsAsync()).status;
    if (status !== "granted") return;
    const projectId = (Constants.expoConfig?.extra as { eas?: { projectId?: string } } | undefined)?.eas?.projectId;
    if (!projectId) return;
    const { data: token } = await Notifications.getExpoPushTokenAsync({ projectId });
    const lang = locale === "bn" || locale === "hi" ? locale : "en";
    const platform = Platform.OS === "android" || Platform.OS === "ios" ? Platform.OS : "";
    const { error } = await api.notify.POST("/v1/notify/devices", { body: { token, app: "rider", platform, locale: lang } });
    if (!error) await SecureStore.setItemAsync(KEY, token);
  } catch {
    // Push is a nice-to-have; never block the app on it.
  }
}

/** On log out: stop pushes to this phone. Call before the tokens are cleared. */
export async function forgetPush(): Promise<void> {
  try {
    const token = await SecureStore.getItemAsync(KEY);
    if (!token) return;
    await SecureStore.deleteItemAsync(KEY);
    await api.notify.POST("/v1/notify/devices/forget", { body: { token } });
  } catch {
    // ignore
  }
}

/** Opens the right screen when a notification is tapped. */
export function openFromNotification(data: Record<string, unknown> | undefined): void {
  const order = typeof data?.order_id === "string" ? data.order_id : "";
  const thread = typeof data?.thread === "string" ? data.thread : "";
  if (thread) router.push({ pathname: "/chat", params: { thread } });
  else if (data?.type === "tip") router.push("/earnings");
  else if (data?.type === "level") router.push("/level");
  else if (data?.type === "shift") router.push("/shifts");
  else if (order) router.push("/");
}

/** Log out on this phone, stopping its pushes first. */
export async function signOut(): Promise<void> {
  await forgetPush();
  await logout();
}
