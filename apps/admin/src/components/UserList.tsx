"use client";

import type { AdminUser } from "@fd/api-client";
import { useTable, useUpdate } from "@refinedev/core";
import Link from "next/link";
import { useState } from "react";

import { Empty, ErrorNote, Pager, Pill, when } from "@/components/ui";

const ROLES = ["customer", "rider", "restaurant_owner", "restaurant_manager", "restaurant_staff", "admin"];

/** Users newest first. With fixedRole the role filter is locked (the Riders page). */
export function UserList({ title, fixedRole }: { title: string; fixedRole?: string }) {
  const { tableQuery, currentPage, setCurrentPage, pageCount, setFilters } = useTable<AdminUser>({
    resource: "users",
    pagination: { pageSize: 25 },
    filters: fixedRole ? { permanent: [{ field: "role", operator: "eq", value: fixedRole }] } : undefined,
    syncWithLocation: !fixedRole,
  });
  const { mutate: update, mutation } = useUpdate();
  const [q, setQ] = useState("");
  const [role, setRole] = useState("");
  const rows = tableQuery.data?.data ?? [];

  function apply(nextRole = role) {
    setFilters(
      [
        { field: "q", operator: "contains", value: q || undefined },
        ...(fixedRole ? [] : [{ field: "role", operator: "eq" as const, value: nextRole || undefined }]),
      ],
      "replace",
    );
    setCurrentPage(1);
  }

  function toggle(u: AdminUser) {
    const next = u.status === "active" ? "disabled" : "active";
    if (next === "disabled" && !window.confirm(`Disable ${u.full_name}? They won't be able to log in.`)) return;
    update({ resource: "users", id: u.id, values: { status: next }, mutationMode: "optimistic", successNotification: false });
  }

  return (
    <>
      {fixedRole ? <h2>{title}</h2> : <h1>{title}</h1>}
      <form
        className="filters"
        onSubmit={(e) => {
          e.preventDefault();
          apply();
        }}
      >
        <input className="search" placeholder="Name, phone or email" aria-label="Search users" value={q} onChange={(e) => setQ(e.target.value)} />
        {!fixedRole && (
          <select
            aria-label="Role"
            value={role}
            onChange={(e) => {
              setRole(e.target.value);
              apply(e.target.value);
            }}
          >
            <option value="">Any role</option>
            {ROLES.map((r) => (
              <option key={r} value={r}>
                {r.replace("_", " ")}
              </option>
            ))}
          </select>
        )}
        <button className="btn">Search</button>
      </form>
      {fixedRole === "rider" && (
        <p className="muted">
          Add a rider with <code>idctl create-rider -phone … -name … -dob …</code>. Rider sign-up and KYC come in a later update.
        </p>
      )}
      <ErrorNote error={tableQuery.error ?? mutation.error} />
      <table className="grid">
        <thead>
          <tr>
            <th>Name</th>
            <th>Phone / email</th>
            <th>Roles</th>
            <th>Joined</th>
            <th>Status</th>
            <th />
          </tr>
        </thead>
        <tbody>
          {rows.map((u) => (
            <tr key={u.id} className={u.status === "disabled" ? "off" : ""}>
              <td>{u.full_name}</td>
              <td>{u.phone || u.email}</td>
              <td>
                {u.roles.map((r) => (
                  <span key={r.name + (r.scope ?? "")} className="tag">
                    {r.name.replace("_", " ")}
                    {r.scope ? (
                      <>
                        {" "}
                        <Link href={`/restaurants/${r.scope}`}>↗</Link>
                      </>
                    ) : null}
                  </span>
                ))}
              </td>
              <td>{when(u.created_at)}</td>
              <td>
                <Pill value={u.status} />
              </td>
              <td>
                <button className={u.status === "active" ? "btn btn-small btn-danger" : "btn btn-small"} onClick={() => toggle(u)}>
                  {u.status === "active" ? "Disable" : "Enable"}
                </button>
              </td>
            </tr>
          ))}
        </tbody>
      </table>
      {!tableQuery.isLoading && rows.length === 0 && <Empty>No users match.</Empty>}
      <Pager page={currentPage} pageCount={pageCount} setPage={setCurrentPage} busy={tableQuery.isFetching} />
    </>
  );
}
