import type { ChatMessage } from "@fd/api-client";

/** A message on screen: sent ones have an id; ones still sending have a negative id. */
export type Shown = ChatMessage & { pending?: boolean; failed?: boolean };

/** Adds newly fetched messages, dropping duplicates and keeping id order. */
export function mergeMessages(have: Shown[], incoming: ChatMessage[]): Shown[] {
  const seen = new Set(have.filter((m) => m.id > 0).map((m) => m.id));
  const fresh = incoming.filter((m) => !seen.has(m.id));
  if (fresh.length === 0) return have;
  const sent = [...have.filter((m) => m.id > 0), ...fresh].sort((a, b) => a.id - b.id);
  return [...sent, ...have.filter((m) => m.id < 0)];
}

/** The highest id we already have, for asking only for newer messages. */
export function lastId(have: Shown[]): number {
  return have.reduce((n, m) => (m.id > n ? m.id : n), 0);
}

/** Replaces a message that was sending with what the server stored. */
export function confirmSent(have: Shown[], tempId: number, saved: ChatMessage): Shown[] {
  const rest = have.filter((m) => m.id !== tempId && m.id !== saved.id);
  return mergeMessages(rest, [saved]);
}

/** Marks a sending message as failed so the person can try again. */
export function markFailed(have: Shown[], tempId: number): Shown[] {
  return have.map((m) => (m.id === tempId ? { ...m, pending: false, failed: true } : m));
}

/**
 * The phone link for a masked call: dial the shared number, wait, then key in
 * the PIN so the call reaches the right person without showing anyone's number.
 */
export function maskedCallUrl(number: string, pin: string): string {
  return `tel:${number.replace(/[^\d+]/g, "")},,${pin}%23`;
}
