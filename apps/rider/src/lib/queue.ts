/**
 * Offline queue rules (pure, unit tested). The rider's own status updates,
 * "delivered" and call attempts at a closed door, must not be lost when the
 * signal drops in a stairwell. They wait here and are sent again when the
 * phone is back online. The store that keeps them is in outbox.ts.
 */

export type QueuedAction =
  | { kind: "deliver"; orderId: string; code: string; otp: string; at: number }
  | { kind: "call"; orderId: string; at: number };

/** Adds an action. A newer one of the same kind for the same order replaces the old. */
export function enqueue(queue: QueuedAction[], a: QueuedAction): QueuedAction[] {
  return [...queue.filter((q) => !(q.kind === a.kind && q.orderId === a.orderId)), a];
}

/** What a send attempt came back with. */
export type SendResult = { networkError: true } | { status: number; code?: string };

/**
 * done: the server has it (or it was already applied, e.g. sent twice);
 * retry: no answer or a server hiccup, keep it;
 * rejected: the server said no for good (wrong code): tell the rider.
 */
export type Outcome = "done" | "retry" | "rejected";

export function outcomeOf(r: SendResult): Outcome {
  if ("networkError" in r) return "retry";
  if (r.status < 300) return "done";
  if (r.status >= 500 || r.status === 408 || r.status === 429) return "retry";
  // Already delivered or the trip already ended: the earlier send got through.
  if (r.code === "invalid_transition" || r.code === "trip_over") return "done";
  if (r.status === 401) return "retry"; // token refresh races; try again next time
  return "rejected";
}

/** True when an error from fetch means "no network" rather than an answer. */
export function isNetworkError(e: unknown): boolean {
  return e instanceof TypeError || (e instanceof Error && /network|failed to fetch|timeout/i.test(e.message));
}
