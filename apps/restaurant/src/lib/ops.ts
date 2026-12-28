import type { OpsStatus } from "@fd/api-client";

export type OpsBanner = { kind: "paused"; misses: number } | { kind: "warn"; misses: number; pauseAfter: number } | null;

/**
 * What to tell the kitchen about missed orders: that we paused it (while it's
 * still off), or a warning once it's close to being paused.
 */
export function opsBanner(s: OpsStatus | undefined, accepting: boolean): OpsBanner {
  if (!s || s.misses === 0) return null;
  if (s.paused_by_ops && !accepting) return { kind: "paused", misses: s.misses };
  if (s.misses >= s.alert_after && (s.pause_after === 0 || s.misses < s.pause_after)) {
    return { kind: "warn", misses: s.misses, pauseAfter: s.pause_after };
  }
  return null;
}
