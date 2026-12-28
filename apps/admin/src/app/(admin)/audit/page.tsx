"use client";

import type { AuditEvent } from "@fd/api-client";
import { useInfiniteQuery } from "@tanstack/react-query";
import { useSearchParams, useRouter } from "next/navigation";
import { Suspense, useState } from "react";

import { Empty, ErrorNote, when } from "@/components/ui";
import { describeAudit } from "@/lib/auditText";
import { useSession } from "@/lib/session";

const PAGE = 50;

/** Every change staff made in any service, newest first (#30, admins only). */
export default function AuditPage() {
  return (
    <Suspense fallback={<p className="muted">Loading…</p>}>
      <AuditLog />
    </Suspense>
  );
}

function AuditLog() {
  const { api } = useSession();
  const params = useSearchParams();
  const router = useRouter();
  const actor = params.get("actor") ?? "";
  const [open, setOpen] = useState<number | null>(null);
  const log = useInfiniteQuery({
    queryKey: ["audit", actor],
    initialPageParam: 0,
    queryFn: async ({ pageParam }) => {
      const { data } = await api.identity.GET("/v1/admin/audit", {
        params: { query: { limit: PAGE, ...(pageParam ? { before_id: pageParam } : {}), ...(actor ? { actor_id: actor } : {}) } },
        cache: "no-store",
      });
      if (!data) throw new Error("Could not load the audit log");
      return data.events;
    },
    getNextPageParam: (last) => (last.length === PAGE ? last[last.length - 1]!.id : undefined),
  });
  const events = log.data?.pages.flat() ?? [];
  const who = actor ? events.find((e) => e.actor_id === actor) : undefined;

  return (
    <main>
      <h1>Audit log</h1>
      <p className="muted">
        Every change made by staff in the admin panel or the restaurant dashboard, including ones that were refused. Passwords, bank numbers and
        codes are hidden.
      </p>
      {actor && (
        <p className="banner">
          Showing only {who ? who.actor_name : "one person"}.{" "}
          <button className="btn btn-small" onClick={() => router.push("/audit")}>
            Show everyone
          </button>
        </p>
      )}
      <ErrorNote error={log.error} />
      {log.isLoading && <p className="muted">Loading…</p>}
      {log.data && events.length === 0 && <Empty>Nothing yet.</Empty>}
      {events.length > 0 && (
        <table className="grid">
          <thead>
            <tr>
              <th>When</th>
              <th>Who</th>
              <th>What</th>
              <th>Result</th>
            </tr>
          </thead>
          <tbody>
            {events.map((e) => (
              <Row key={e.id} e={e} open={open === e.id} toggle={() => setOpen(open === e.id ? null : e.id)} onWho={() => router.push(`/audit?actor=${e.actor_id}`)} />
            ))}
          </tbody>
        </table>
      )}
      {log.hasNextPage && (
        <p>
          <button className="btn" disabled={log.isFetchingNextPage} onClick={() => void log.fetchNextPage()}>
            {log.isFetchingNextPage ? "Loading…" : "Load older"}
          </button>
        </p>
      )}
    </main>
  );
}

function Row({ e, open, toggle, onWho }: { e: AuditEvent; open: boolean; toggle: () => void; onWho: () => void }) {
  const ok = e.status < 400;
  return (
    <>
      <tr>
        <td>{when(e.at)}</td>
        <td>
          <button className="link" onClick={onWho} title="Show only this person">
            {e.actor_name || e.actor_email}
          </button>
          <div className="muted">{e.roles.join(", ")}</div>
        </td>
        <td>
          {describeAudit(e)}
          <div>
            <button className="link muted" onClick={toggle} aria-expanded={open}>
              {open ? "Hide details" : "Details"}
            </button>
          </div>
        </td>
        <td>
          <span className={ok ? "pill pill-ok" : "pill pill-bad"}>{ok ? "Done" : `Refused (${e.status})`}</span>
        </td>
      </tr>
      {open && (
        <tr>
          <td colSpan={4}>
            <code>
              {e.method} {e.path}
            </code>{" "}
            <span className="muted">
              · {e.service} · from {e.ip || "unknown"}
            </span>
            {e.body && <pre className="code-block">{JSON.stringify(e.body, null, 2)}</pre>}
          </td>
        </tr>
      )}
    </>
  );
}
