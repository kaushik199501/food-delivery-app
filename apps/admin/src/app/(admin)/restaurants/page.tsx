"use client";

import type { Restaurant } from "@fd/api-client";
import { useTable, useUpdate } from "@refinedev/core";
import Link from "next/link";
import { useState } from "react";

import { Empty, ErrorNote, Pager, rupees } from "@/components/ui";

export default function RestaurantsList() {
  const { tableQuery, currentPage, setCurrentPage, pageCount, setFilters } = useTable<Restaurant>({
    resource: "restaurants",
    pagination: { pageSize: 25 },
    syncWithLocation: true,
  });
  const { mutate: update, mutation } = useUpdate();
  const [q, setQ] = useState("");
  const rows = tableQuery.data?.data ?? [];

  return (
    <>
      <h1>Restaurants</h1>
      <form
        className="filters"
        onSubmit={(e) => {
          e.preventDefault();
          setFilters([{ field: "q", operator: "contains", value: q || undefined }], "replace");
          setCurrentPage(1);
        }}
      >
        <input className="search" placeholder="Name or area" aria-label="Search restaurants" value={q} onChange={(e) => setQ(e.target.value)} />
        <button className="btn">Search</button>
      </form>
      <ErrorNote error={tableQuery.error ?? mutation.error} />
      <table className="grid">
        <thead>
          <tr>
            <th>Name</th>
            <th>Area</th>
            <th>Cuisines</th>
            <th className="num">Rating</th>
            <th className="num">For two</th>
            <th>Taking orders</th>
          </tr>
        </thead>
        <tbody>
          {rows.map((r) => (
            <tr key={r.id}>
              <td>
                <Link href={`/restaurants/${r.id}`}>{r.name}</Link>
              </td>
              <td>{r.area}</td>
              <td className="muted">{r.cuisines.join(", ")}</td>
              <td className="num">
                {r.rating.toFixed(1)} <span className="muted">({r.rating_count})</span>
              </td>
              <td className="num">{rupees(r.avg_cost_for_two_paise)}</td>
              <td>
                <button
                  className="switch"
                  role="switch"
                  aria-checked={r.is_accepting_orders}
                  aria-label={`${r.name} taking orders`}
                  onClick={() =>
                    update({
                      resource: "restaurants",
                      id: r.id,
                      values: { accepting: !r.is_accepting_orders },
                      // Flip at once; Refine rolls back if the server refuses.
                      mutationMode: "optimistic",
                      successNotification: false,
                    })
                  }
                >
                  <span className="track" />
                  {r.is_accepting_orders ? "Open" : "Paused"}
                </button>
              </td>
            </tr>
          ))}
        </tbody>
      </table>
      {!tableQuery.isLoading && rows.length === 0 && <Empty>No restaurants match.</Empty>}
      <Pager page={currentPage} pageCount={pageCount} setPage={setCurrentPage} busy={tableQuery.isFetching} />
    </>
  );
}
