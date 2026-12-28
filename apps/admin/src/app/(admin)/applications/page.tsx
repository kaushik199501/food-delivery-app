"use client";

import type { ApplicationStatus } from "@fd/api-client";
import { useQuery } from "@tanstack/react-query";
import Link from "next/link";
import { useState } from "react";

import { Empty, ErrorNote, when } from "@/components/ui";
import { STATUS_LABEL } from "@/lib/applications";
import { useSession } from "@/lib/session";

const TABS: ApplicationStatus[] = ["submitted", "changes_requested", "draft", "approved", "rejected"];
const PAGE = 25;

/** Restaurant sign-ups, oldest waiting first. */
export default function ApplicationsPage() {
  const { api } = useSession();
  const [status, setStatus] = useState<ApplicationStatus>("submitted");
  const [page, setPage] = useState(0);
  const list = useQuery({
    queryKey: ["applications", status, page],
    queryFn: async () => {
      const { data } = await api.catalog.GET("/v1/admin/applications", { params: { query: { status, limit: PAGE, offset: page * PAGE } } });
      if (!data) throw new Error("Could not load sign-ups");
      return data;
    },
    refetchInterval: 30_000,
  });
  const rows = list.data?.applications ?? [];

  return (
    <>
      <h1>Restaurant sign-ups</h1>
      <p className="muted">
        Check each restaurant&apos;s details and documents. Approving creates the restaurant, closed to orders until the owner
        adds a menu. Verification is simulated until providers are chosen.
      </p>
      <div className="filters" role="tablist">
        {TABS.map((s) => (
          <button
            key={s}
            role="tab"
            aria-selected={s === status}
            className="btn btn-small btn-chip"
            aria-pressed={s === status}
            onClick={() => {
              setStatus(s);
              setPage(0);
            }}
          >
            {STATUS_LABEL[s]} <span className="muted">({list.data?.counts[s] ?? "…"})</span>
          </button>
        ))}
      </div>
      <ErrorNote error={list.error} />
      {!list.isLoading && rows.length === 0 && <Empty>Nothing here.</Empty>}
      {rows.length > 0 && (
        <table className="grid">
          <thead>
            <tr>
              <th>Restaurant</th>
              <th>Area</th>
              <th>Name on PAN</th>
              <th>{status === "submitted" ? "Sent" : "Last reviewed"}</th>
            </tr>
          </thead>
          <tbody>
            {rows.map((r) => (
              <tr key={r.id}>
                <td>
                  <Link href={`/applications/${r.id}`}>{r.outlet_name || "(no name yet)"}</Link>
                </td>
                <td>{r.area}</td>
                <td>{r.legal_name}</td>
                <td className="muted">{when((status === "submitted" ? r.submitted_at : r.reviewed_at) ?? undefined)}</td>
              </tr>
            ))}
          </tbody>
        </table>
      )}
      <div className="pager">
        <button className="btn btn-small" disabled={page === 0} onClick={() => setPage(page - 1)}>‹ Previous</button>
        <span className="muted">Page {page + 1}</span>
        <button className="btn btn-small" disabled={!list.data?.has_more} onClick={() => setPage(page + 1)}>Next ›</button>
      </div>
    </>
  );
}
