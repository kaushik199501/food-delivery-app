"use client";

import type { StaffMember, StaffRole } from "@fd/api-client";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import Link from "next/link";
import { useState, type FormEvent } from "react";

import { Empty, ErrorNote, when } from "@/components/ui";
import { ROLE_LABELS, STAFF_ROLES } from "@/lib/access";
import { useSession } from "@/lib/session";

const KEY = ["staff"];

/**
 * Staff and their areas (#30, admins only). Each colleague gets one or more
 * areas of the panel; an admin can do everything. Every change anyone makes
 * is in the Audit log.
 */
export default function StaffPage() {
  const { api, tokens } = useSession();
  const qc = useQueryClient();
  const me = tokens?.user.id;
  const [find, setFind] = useState("");
  const list = useQuery({
    queryKey: KEY,
    queryFn: async () => {
      const { data } = await api.identity.GET("/v1/admin/staff", { cache: "no-store" });
      if (!data) throw new Error("Could not load staff");
      return data.staff;
    },
  });

  // Optimistic: the ticks change at once and go back if the server refuses.
  const setRoles = useMutation({
    mutationFn: async ({ id, roles }: { id: string; roles: StaffRole[] }) => {
      const { error } = await api.identity.PUT("/v1/admin/staff/{id}/roles", { params: { path: { id } }, body: { roles } });
      if (error) throw new Error(error.error.message);
    },
    onMutate: async ({ id, roles }) => {
      await qc.cancelQueries({ queryKey: KEY });
      const before = qc.getQueryData<StaffMember[]>(KEY);
      qc.setQueryData<StaffMember[]>(KEY, (l) => l?.map((m) => (m.id === id ? { ...m, roles } : m)));
      return { before };
    },
    onError: (_e, _v, c) => qc.setQueryData(KEY, c?.before),
    onSettled: () => qc.invalidateQueries({ queryKey: KEY }),
  });

  function toggle(m: StaffMember, role: StaffRole) {
    const roles = m.roles.includes(role) ? m.roles.filter((r) => r !== role) : [...m.roles, role];
    if (roles.length === 0 && !confirmRemove(m)) return;
    setRoles.mutate({ id: m.id, roles });
  }

  return (
    <main>
      <h1>Staff</h1>
      <p className="muted">
        Who can use this panel, and which areas each person sees. Untick every area to remove someone&apos;s access. Every change staff make is in
        the <Link href="/audit">Audit log</Link>.
      </p>
      <AddStaff onAdded={() => void qc.invalidateQueries({ queryKey: KEY })} />
      <div className="field" style={{ maxWidth: 360 }}>
        <label htmlFor="s-find">Find a colleague</label>
        <input id="s-find" type="search" value={find} onChange={(e) => setFind(e.target.value)} placeholder="Name or email" />
      </div>
      <ErrorNote error={list.error ?? setRoles.error} />
      {list.data?.length === 0 && <Empty>No staff yet.</Empty>}
      {list.data && list.data.length > 0 && (
        <table className="grid">
          <thead>
            <tr>
              <th>Name</th>
              {STAFF_ROLES.map((r) => (
                <th key={r} title={ROLE_LABELS[r].hint} style={{ textAlign: "center" }}>
                  {ROLE_LABELS[r].label}
                </th>
              ))}
            </tr>
          </thead>
          <tbody>
            {list.data.filter((m) => matches(m, find)).map((m) => (
              <tr key={m.id}>
                <td>
                  <strong>{m.full_name}</strong>
                  <div className="muted">
                    {m.email}
                    {m.status === "disabled" ? " · disabled" : m.totp_enabled ? "" : " · hasn't signed in yet"}
                  </div>
                  <div className="muted">Added {when(m.created_at)}</div>
                </td>
                {STAFF_ROLES.map((r) => (
                  <td key={r} style={{ textAlign: "center" }}>
                    <input
                      type="checkbox"
                      aria-label={`${m.full_name}: ${ROLE_LABELS[r].label}`}
                      checked={m.roles.includes(r)}
                      disabled={m.id === me}
                      title={m.id === me ? "Ask another admin to change your own areas" : ROLE_LABELS[r].hint}
                      onChange={() => toggle(m, r)}
                      style={{ width: 22, height: 22 }}
                    />
                  </td>
                ))}
              </tr>
            ))}
          </tbody>
        </table>
      )}
    </main>
  );
}

function matches(m: StaffMember, q: string): boolean {
  const t = q.trim().toLowerCase();
  return !t || m.full_name.toLowerCase().includes(t) || m.email.toLowerCase().includes(t);
}

function confirmRemove(m: StaffMember): boolean {
  return window.confirm(`Remove ${m.full_name}'s access to the admin panel?`);
}

function AddStaff({ onAdded }: { onAdded: () => void }) {
  const { api } = useSession();
  const [open, setOpen] = useState(false);
  const [email, setEmail] = useState("");
  const [name, setName] = useState("");
  const [roles, setRoles] = useState<StaffRole[]>([]);
  const [made, setMade] = useState<{ name: string; email: string; password: string } | null>(null);
  const add = useMutation({
    mutationFn: async () => {
      const { data, error } = await api.identity.POST("/v1/admin/staff", { body: { email: email.trim(), full_name: name.trim(), roles } });
      if (!data) throw new Error(error?.error.message ?? "Could not add");
      return data;
    },
    onSuccess: (d) => {
      setMade({ name: d.full_name, email: d.email, password: d.temporary_password });
      setEmail("");
      setName("");
      setRoles([]);
      setOpen(false);
      onAdded();
    },
  });
  function submit(e: FormEvent) {
    e.preventDefault();
    add.mutate();
  }
  return (
    <>
      {made && (
        <div className="panel" role="status">
          <h2 style={{ marginTop: 0 }}>{made.name} is added</h2>
          <p>
            Give them this password in person or by phone (it isn&apos;t shown again): <code className="secret">{made.password}</code>
          </p>
          <p className="muted">
            They sign in at this panel with {made.email}, then set up an authenticator app. If they lose it, add them again with another email or
            ask an engineer to reset it.
          </p>
          <button className="btn btn-small" onClick={() => setMade(null)}>
            Done
          </button>
        </div>
      )}
      {!open ? (
        <p>
          <button className="btn btn-primary" onClick={() => setOpen(true)}>
            Add a colleague
          </button>
        </p>
      ) : (
        <form className="panel" onSubmit={submit}>
          <h2 style={{ marginTop: 0 }}>Add a colleague</h2>
          <div className="field">
            <label htmlFor="s-name">Full name</label>
            <input id="s-name" autoFocus value={name} onChange={(e) => setName(e.target.value)} />
          </div>
          <div className="field">
            <label htmlFor="s-email">Work email</label>
            <input id="s-email" type="email" value={email} onChange={(e) => setEmail(e.target.value)} />
          </div>
          <fieldset className="field">
            <legend>Areas</legend>
            {STAFF_ROLES.map((r) => (
              <label key={r} style={{ display: "flex", gap: 8, alignItems: "center", minHeight: 36 }}>
                <input
                  type="checkbox"
                  checked={roles.includes(r)}
                  onChange={() => setRoles((cur) => (cur.includes(r) ? cur.filter((x) => x !== r) : [...cur, r]))}
                />
                <strong>{ROLE_LABELS[r].label}</strong> <span className="muted">{ROLE_LABELS[r].hint}</span>
              </label>
            ))}
          </fieldset>
          <ErrorNote error={add.error} />
          <div className="actions">
            <button className="btn btn-primary" disabled={!name.trim() || !email.trim() || roles.length === 0 || add.isPending}>
              {add.isPending ? "Adding…" : "Add"}
            </button>
            <button type="button" className="btn" onClick={() => setOpen(false)}>
              Cancel
            </button>
          </div>
        </form>
      )}
    </>
  );
}
