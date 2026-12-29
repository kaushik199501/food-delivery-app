import type { Address } from "@fd/api-client";
import type { MessageKey } from "@fd/i18n";

/** The chosen address, else the default, else the first; undefined while loading or when none are saved. */
export function pickAddress(list: Address[] | undefined, chosen: string | null): Address | undefined {
  if (!list?.length) return undefined;
  return list.find((a) => a.id === chosen) ?? list.find((a) => a.is_default) ?? list[0];
}

/** Same rule as the server: deleting the default makes the newest remaining one the default. */
export function removeAddress(list: Address[], id: string): Address[] {
  const gone = list.find((a) => a.id === id);
  const rest = list.filter((a) => a.id !== id);
  if (gone?.is_default && rest.length && !rest.some((a) => a.is_default)) {
    // The list is default-first then newest-first, so rest[0] is the newest.
    return rest.map((a, i) => ({ ...a, is_default: i === 0 }));
  }
  return rest;
}

/** "Home", "Work", or the customer's own name for an "other" address. */
export function labelOf(t: (k: MessageKey) => string, a: Pick<Address, "label" | "label_note">): string {
  if (a.label === "other" && a.label_note) return a.label_note;
  return t(`address.label.${a.label}` as MessageKey);
}
