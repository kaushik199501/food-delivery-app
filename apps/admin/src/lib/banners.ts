import type { AdminBanner, BannerInput } from "@fd/api-client";

export const TARGET_KINDS: { value: BannerInput["target_kind"]; label: string; hint: string }[] = [
  { value: "restaurant", label: "A restaurant", hint: "Opens the restaurant's menu. Shown only to customers it delivers to." },
  { value: "collection", label: "A collection", hint: "Opens the list, e.g. Top rated or Delivered in 30 minutes." },
  { value: "cuisine", label: "A cuisine", hint: "Filters the list to one cuisine, e.g. biryani." },
  { value: "search", label: "A search", hint: "Opens search with these words, e.g. rolls." },
];

export const COLLECTIONS: { value: string; label: string }[] = [
  { value: "top_rated", label: "Top rated near you" },
  { value: "fast", label: "Delivered in 30 minutes" },
  { value: "pure_veg", label: "Pure veg" },
  { value: "budget", label: "Easy on the pocket" },
];

export type BannerForm = {
  id?: string;
  title: string;
  subtitle: string;
  targetKind: BannerInput["target_kind"];
  target: string;
  /** datetime-local values (the admin's own time zone); "" = no limit */
  startsAt: string;
  endsAt: string;
  isActive: boolean;
};

export const emptyBanner: BannerForm = { title: "", subtitle: "", targetKind: "collection", target: "top_rated", startsAt: "", endsAt: "", isActive: true };

/** ISO time → value for <input type="datetime-local"> in local time. */
export function toLocalInput(iso: string | null | undefined): string {
  if (!iso) return "";
  const d = new Date(iso);
  const pad = (n: number) => String(n).padStart(2, "0");
  return `${d.getFullYear()}-${pad(d.getMonth() + 1)}-${pad(d.getDate())}T${pad(d.getHours())}:${pad(d.getMinutes())}`;
}

export function fromBanner(b: AdminBanner): BannerForm {
  return {
    id: b.id,
    title: b.title,
    subtitle: b.subtitle,
    targetKind: b.target_kind,
    target: b.target,
    startsAt: toLocalInput(b.starts_at),
    endsAt: toLocalInput(b.ends_at),
    isActive: b.is_active,
  };
}

export function toInput(f: BannerForm): BannerInput {
  return {
    title: f.title,
    subtitle: f.subtitle,
    target_kind: f.targetKind,
    target: f.target,
    starts_at: f.startsAt ? new Date(f.startsAt).toISOString() : null,
    ends_at: f.endsAt ? new Date(f.endsAt).toISOString() : null,
    is_active: f.isActive,
  };
}

/** Plain-words status for the list. */
export function bannerStatus(b: AdminBanner, now = new Date()): "live" | "scheduled" | "ended" | "off" {
  if (!b.is_active) return "off";
  if (b.live_now) return "live";
  return b.starts_at && new Date(b.starts_at) > now ? "scheduled" : "ended";
}

export const PROBLEMS: Record<string, string> = {
  length: "Please fill this in (2 to 60 letters for the title, up to 120 for the subtitle).",
  format: "This doesn't look right.",
  not_found: "No restaurant with that id. Pick one from the list.",
  range: "The end must be after the start.",
  required: "Choose what the banner opens (pick a restaurant from the list).",
  type: "Use a JPEG, PNG or WebP picture, ideally wide (about 1200 × 560).",
  size: "The picture is over 10 MB.",
};
