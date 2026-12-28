import type { LiveJob, LiveMap, LiveRider } from "@fd/api-client";

export const COLORS = { free: "#16a34a", busy: "#ea580c", searching: "#dc2626", pickup: "#2563eb", drop: "#7c3aed" } as const;

/** Minutes since a trip was created, for "waiting 6 min". */
export function minutesSince(iso: string, now = Date.now()): number {
  return Math.max(0, Math.floor((now - Date.parse(iso)) / 60_000));
}

export interface LiveSummary {
  free: LiveRider[];
  busy: LiveRider[];
  searching: LiveJob[];
  onTrip: LiveJob[];
}

/** Splits the live map into the side lists; trips still looking for a rider come first, oldest first. */
export function summarize(m: LiveMap): LiveSummary {
  const free = m.riders.filter((r) => !r.busy_order_id).sort((a, b) => a.name.localeCompare(b.name));
  const busy = m.riders.filter((r) => r.busy_order_id).sort((a, b) => a.name.localeCompare(b.name));
  const byAge = (a: LiveJob, b: LiveJob) => Date.parse(a.created_at) - Date.parse(b.created_at);
  return {
    free,
    busy,
    searching: m.jobs.filter((j) => j.status === "searching").sort(byAge),
    onTrip: m.jobs.filter((j) => j.status === "assigned").sort(byAge),
  };
}

/** Whether staff can still move a trip to another rider (not once the food is picked up). */
export const canReassign = (j: LiveJob) => j.status === "assigned" && !j.picked_up;
