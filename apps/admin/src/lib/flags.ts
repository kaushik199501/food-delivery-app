import type { Flag, FlagGroup, FlagInput } from "@fd/api-client";

export const GROUPS: { value: FlagGroup; label: string }[] = [
  { value: "customer", label: "Customers" },
  { value: "rider", label: "Riders" },
  { value: "restaurant", label: "Restaurants" },
  { value: "staff", label: "Staff" },
  { value: "guest", label: "Not signed in" },
];

export const KEY_RULE = /^[a-z][a-z0-9_]{1,48}$/;

/** "Name or kebab case" to a flag key: "New checkout" -> new_checkout. */
export function toKey(s: string): string {
  return s
    .trim()
    .toLowerCase()
    .replace(/[^a-z0-9]+/g, "_")
    .replace(/^_+|_+$/g, "")
    .replace(/^[0-9_]+/, "")
    .slice(0, 49);
}

/** Who a flag reaches, in a sentence. zoneName finds zone names. */
export function audience(f: Pick<Flag, "enabled" | "zones" | "groups" | "percent">, zoneName: (id: string) => string): string {
  if (!f.enabled) return "Off for everyone";
  const who = f.groups?.length ? GROUPS.filter((g) => f.groups!.includes(g.value)).map((g) => g.label.toLowerCase()).join(", ") : "everyone";
  const where = f.zones?.length ? ` in ${f.zones.map(zoneName).join(", ")}` : "";
  const share = f.percent >= 100 ? "" : f.percent <= 0 ? " (0%: nobody yet)" : ` (${f.percent}% of them)`;
  return `On for ${who}${where}${share}`;
}

export type FlagForm = { key: string; isNew: boolean } & Required<Pick<FlagInput, "description" | "enabled" | "percent">> & {
    zones: string[];
    groups: FlagGroup[];
  };

export const emptyFlag = (): FlagForm => ({ key: "", isNew: true, description: "", enabled: false, percent: 100, zones: [], groups: [] });

export const fromFlag = (f: Flag): FlagForm => ({
  key: f.key,
  isNew: false,
  description: f.description ?? "",
  enabled: f.enabled,
  percent: f.percent,
  zones: f.zones ?? [],
  groups: f.groups ?? [],
});
