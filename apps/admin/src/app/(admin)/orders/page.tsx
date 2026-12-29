"use client";

import type { Order } from "@fd/api-client";
import { useTable } from "@refinedev/core";
import Link from "next/link";
import { useState } from "react";

import { Empty, ErrorNote, Pager, Pill, rupees, when } from "@/components/ui";
import { payLabel } from "@/lib/payments";

const STATUSES = ["awaiting_payment", "scheduled", "placed", "accepted", "ready", "picked_up", "delivered", "rejected", "cancelled"];

export default function OrdersList() {
  const { tableQuery, currentPage, setCurrentPage, pageCount, setFilters } = useTable<Order>({
    resource: "orders",
    pagination: { pageSize: 25 },
    syncWithLocation: true,
    queryOptions: { refetchInterval: 15_000 },
  });
  const [code, setCode] = useState("");
  const [status, setStatus] = useState("");
  const rows = tableQuery.data?.data ?? [];

  function apply(next: { code?: string; status?: string }) {
    const c = next.code ?? code;
    const s = next.status ?? status;
    setFilters(
      [
        { field: "code", operator: "eq", value: c || undefined },
        { field: "status", operator: "eq", value: s || undefined },
      ],
      "replace",
    );
    setCurrentPage(1);
  }

  return (
    <>
      <h1>Orders</h1>
      <form
        className="filters"
        onSubmit={(e) => {
          e.preventDefault();
          apply({});
        }}
      >
        <input className="search" placeholder="Order code, e.g. K7Q-241" aria-label="Order code" value={code} onChange={(e) => setCode(e.target.value)} />
        <select
          aria-label="Status"
          value={status}
          onChange={(e) => {
            setStatus(e.target.value);
            apply({ status: e.target.value });
          }}
        >
          <option value="">Any status</option>
          {STATUSES.map((s) => (
            <option key={s} value={s}>
              {s.replace("_", " ")}
            </option>
          ))}
        </select>
        <button className="btn">Search</button>
      </form>
      <ErrorNote error={tableQuery.error} />
      <table className="grid">
        <thead>
          <tr>
            <th>Code</th>
            <th>Restaurant</th>
            <th>Status</th>
            <th className="num">Total</th>
            <th>Payment</th>
            <th>Placed</th>
          </tr>
        </thead>
        <tbody>
          {rows.map((o) => (
            <tr key={o.id}>
              <td>
                <Link href={`/orders/${o.id}`} className="code">
                  {o.code}
                </Link>
              </td>
              <td>{o.restaurant_name}</td>
              <td>
                <Pill value={o.status} />
              </td>
              <td className="num">{rupees(o.bill.total_paise)}</td>
              <td>
                {payLabel(o)}
              </td>
              <td>{when(o.placed_at)}</td>
            </tr>
          ))}
        </tbody>
      </table>
      {!tableQuery.isLoading && rows.length === 0 && <Empty>No orders match.</Empty>}
      {tableQuery.isLoading && <Empty>Loading…</Empty>}
      <Pager page={currentPage} pageCount={pageCount} setPage={setCurrentPage} busy={tableQuery.isFetching} />
    </>
  );
}
