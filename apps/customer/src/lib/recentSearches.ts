import { parseRecent } from "@fd/customer-core/discovery";
import * as SecureStore from "expo-secure-store";

const KEY = "recent-searches";

export async function loadRecent(): Promise<string[]> {
  try {
    return parseRecent(await SecureStore.getItemAsync(KEY));
  } catch {
    return [];
  }
}

export async function saveRecent(list: string[]): Promise<void> {
  try {
    if (list.length) await SecureStore.setItemAsync(KEY, JSON.stringify(list));
    else await SecureStore.deleteItemAsync(KEY);
  } catch {
    // Not being able to remember searches never blocks searching.
  }
}
