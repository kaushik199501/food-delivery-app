"use client";

import type { ReactNode } from "react";

/** Paise as rupees, e.g. 43340 -> ₹433.40. Admin is English-only for now. */
export const rupees = (p: number) =>
  new Intl.NumberFormat("en-IN", { style: "currency", currency: "INR", minimumFractionDigits: p % 100 === 0 ? 0 : 2 }).format(p / 100);

export const when = (iso?: string) =>
  iso ? new Intl.DateTimeFormat("en-IN", { day: "numeric", month: "short", hour: "numeric", minute: "2-digit" }).format(new Date(iso)) : "";

const STATUS_TONE: Record<string, string> = {
  awaiting_payment: "warn",
  captured: "ok",
  processed: "ok",
  pending: "warn",
  created: "warn",
  failed: "bad",
  ok: "ok",
  bad: "bad",
  scheduled: "info",
  placed: "warn",
  accepted: "info",
  ready: "info",
  picked_up: "info",
  delivered: "ok",
  rejected: "bad",
  cancelled: "bad",
  active: "ok",
  disabled: "bad",
  paid: "ok",
  sending: "info",
};

export function Pill({ value, label }: { value: string; label?: string }) {
  return <span className={`pill pill-${STATUS_TONE[value] ?? "info"}`}>{label ?? value.replace("_", " ")}</span>;
}

export function Pager({ page, pageCount, setPage, busy }: { page: number; pageCount: number; setPage: (n: number) => void; busy?: boolean }) {
  return (
    <div className="pager">
      <button className="btn btn-small" disabled={page <= 1 || busy} onClick={() => setPage(page - 1)}>
        ‹ Newer
      </button>
      <span className="muted">Page {page}</span>
      <button className="btn btn-small" disabled={page >= pageCount || busy} onClick={() => setPage(page + 1)}>
        Older ›
      </button>
    </div>
  );
}

export function Empty({ children }: { children: ReactNode }) {
  return <div className="empty">{children}</div>;
}

export function ErrorNote({ error }: { error: unknown }) {
  if (!error) return null;
  const raw = (error as { message?: string }).message ?? "Something went wrong";
  const msg = raw.charAt(0).toUpperCase() + raw.slice(1);
  return (
    <div className="banner banner-warn" role="alert">
      {msg}
    </div>
  );
}
