import * as Location from "expo-location";
import * as SecureStore from "expo-secure-store";
import * as TaskManager from "expo-task-manager";

import { api, useSession } from "./session";

// While a rider is online, the phone reports its position every ~15 s, also
// with the app in the background or the screen off. Android shows a
// notification for as long as this runs, which is also the rider's reminder
// that they are online.
export const LOCATION_TASK = "rider-location";
const ONLINE_KEY = "rider.online.v1";

async function report({ coords, mocked }: Location.LocationObject): Promise<unknown> {
  // The task can run headless (app closed), before the root layout loaded the tokens.
  if (!useSession.getState().ready) await useSession.getState().load();
  if (!useSession.getState().tokens) return undefined;
  const { error } = await api.dispatch.POST("/v1/dispatch/rider/online", { body: { lat: coords.latitude, lng: coords.longitude, mocked: mocked ?? false } });
  return error;
}

// Must be defined at module load, so this file is imported by the root layout.
TaskManager.defineTask<{ locations: Location.LocationObject[] }>(LOCATION_TASK, async ({ data, error }) => {
  const last = data?.locations?.at(-1);
  if (error || !last) return;
  try {
    await report(last);
  } catch {
    // Offline for a moment: the next update tries again.
  }
});

export type GoOnlineResult = "ok" | "no_permission" | "foreground_only" | "no_fix";

/**
 * Asks for location (and "Allow all the time" for the background), reports
 * the first position and starts background updates. "foreground_only" means
 * the rider refused background location: offers still come while the app is
 * open, and the home screen explains how to fix it.
 */
export async function goOnline(notification: { title: string; body: string }): Promise<GoOnlineResult> {
  const fg = await Location.requestForegroundPermissionsAsync();
  if (fg.status !== "granted") return "no_permission";
  const bg = await Location.requestBackgroundPermissionsAsync().catch(() => ({ status: "denied" as const }));

  let pos: Location.LocationObject | null = null;
  try {
    pos = await Location.getCurrentPositionAsync({ accuracy: Location.Accuracy.High });
  } catch {
    pos = await Location.getLastKnownPositionAsync();
  }
  if (!pos) return "no_fix";
  // Refused (e.g. documents not finished): say why instead of starting tracking.
  const refused = await report(pos);
  if (refused) throw Object.assign(new Error("online"), { body: refused });
  await SecureStore.setItemAsync(ONLINE_KEY, "1");

  if (!(await Location.hasStartedLocationUpdatesAsync(LOCATION_TASK))) {
    await Location.startLocationUpdatesAsync(LOCATION_TASK, {
      accuracy: Location.Accuracy.High,
      timeInterval: 15_000,
      distanceInterval: 0,
      pausesUpdatesAutomatically: false,
      foregroundService: { notificationTitle: notification.title, notificationBody: notification.body, notificationColor: "#0F7B5F" },
    });
  }
  return bg.status === "granted" ? "ok" : "foreground_only";
}

export async function goOffline(): Promise<void> {
  await SecureStore.deleteItemAsync(ONLINE_KEY).catch(() => {});
  if (await Location.hasStartedLocationUpdatesAsync(LOCATION_TASK).catch(() => false)) {
    await Location.stopLocationUpdatesAsync(LOCATION_TASK).catch(() => {});
  }
  await api.dispatch.POST("/v1/dispatch/rider/offline").catch(() => {});
}

/** True if the rider left the app online (we resume updates after a restart). */
export async function wantsOnline(): Promise<boolean> {
  return (await SecureStore.getItemAsync(ONLINE_KEY).catch(() => null)) === "1";
}
