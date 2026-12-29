import * as Application from "expo-application";
import * as Crypto from "expo-crypto";
import * as SecureStore from "expo-secure-store";
import { Platform } from "react-native";

const KEY = "device.v1";
let cached: Promise<string | null> | undefined;

/**
 * An id for this phone, so new-customer coupons work once per phone (#53). On
 * Android it is a hash of the id Android gives this app alone, which stays the
 * same after a reinstall; elsewhere a random id kept in secure storage. No
 * hardware number is read, and only the hash leaves the phone.
 */
export function deviceId(): Promise<string | null> {
  cached ??= read().catch(() => null);
  return cached;
}

async function read(): Promise<string> {
  const android = Platform.OS === "android" ? Application.getAndroidId() : null;
  if (android) return Crypto.digestStringAsync(Crypto.CryptoDigestAlgorithm.SHA256, `fd-device:${android}`);
  const saved = await SecureStore.getItemAsync(KEY);
  if (saved) return saved;
  const id = Crypto.randomUUID();
  await SecureStore.setItemAsync(KEY, id);
  return id;
}
