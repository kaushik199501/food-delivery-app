/** Helpers for the Messages page (#26). */

export type Lang = "en" | "bn" | "hi";
export type Draft = Record<Lang, { title: string; body: string }>;

export const emptyDraft = (): Draft => ({ en: { title: "", body: "" }, bn: { title: "", body: "" }, hi: { title: "", body: "" } });

/** Text messages can't be long; push titles show on one line. */
export const LIMITS = { title: 65, sms: 300, body: 1000 };

/** What's wrong with a campaign before it goes out, or null. */
export function campaignProblem(name: string, channel: string, draft: Draft): string | null {
  if (!name.trim()) return "Give the offer a name (only staff see it).";
  if (!draft.en.body.trim()) return "Write the English message. Bengali and Hindi are optional; people without them get English.";
  for (const lang of ["en", "bn", "hi"] as const) {
    const { title, body } = draft[lang];
    if (title.trim().length > LIMITS.title) return `The ${lang} title is longer than ${LIMITS.title} characters.`;
    const max = channel === "sms" || channel === "whatsapp" ? LIMITS.sms : LIMITS.body;
    if (body.trim().length > max) return `The ${lang} message is longer than ${max} characters.`;
    if (title.trim() && !body.trim()) return `The ${lang} title has no message.`;
  }
  return null;
}

/** Only the languages that were written, trimmed, for the API. */
export function campaignContent(draft: Draft): Partial<Draft> {
  const out: Partial<Draft> = {};
  for (const lang of ["en", "bn", "hi"] as const) {
    const body = draft[lang].body.trim();
    if (body) out[lang] = { title: draft[lang].title.trim(), body };
  }
  return out;
}

/** The person a support thread belongs to, from "support:<id>". */
export function threadUser(thread: string): string {
  return thread.startsWith("support:") ? thread.slice("support:".length) : "";
}
