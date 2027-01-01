"use client";

import type { RiderRisk, RiskAccount, RiskCase, RiskState } from "@fd/api-client";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import Link from "next/link";
import { useState, type FormEvent } from "react";

import { Empty, ErrorNote, Pager, Pill, rupees, when } from "@/components/ui";
import { hasAny } from "@/lib/access";
import { caseText, KIND_LABEL, riderText } from "@/lib/fraud";
import { useSession } from "@/lib/session";

type Tab = "customers" | "riders" | "decided";
const PAGE = 25;
const STATE: Record<RiskState, { tone: string; label: string }> = {
  ok: { tone: "active", label: "No limits" },
  limited: { tone: "pending", label: "Limited" },
  blocked: { tone: "failed", label: "Blocked" },
};

function fail(error: unknown, fallback: string): Error {
  return new Error((error as { error?: { message?: string } } | undefined)?.error?.message ?? fallback);
}

/** The fraud queue (#53): what the checks found, and what we decided about it. */
export default function FraudPage() {
  const { tokens } = useSession();
  const roles = tokens?.user.roles ?? [];
  const seesRiders = hasAny(roles, "staff_ops", "staff_support");
  const [tab, setTab] = useState<Tab>("customers");
  return (
    <main>
      <h1>Fraud checks</h1>
      <p className="muted">
        The checks only point; nobody is limited or blocked until one of us decides. <strong>Limited</strong> customers can order, but get no coupons, invite rewards or automatic
        refunds. <strong>Blocked</strong> people can&apos;t sign in or order.
      </p>
      <div className="filters" role="tablist">
        {(
          [
            ["customers", "Customers"],
            ["riders", "Riders"],
            ["decided", "Limited and blocked"],
          ] as const
        )
          .filter(([k]) => k !== "riders" || seesRiders)
          .map(([k, label]) => (
            <button key={k} role="tab" aria-selected={tab === k} aria-pressed={tab === k} className="btn btn-small btn-chip" onClick={() => setTab(k)}>
              {label}
            </button>
          ))}
      </div>
      {tab === "customers" ? (
        <Customers canDecide={hasAny(roles, "staff_support", "staff_ops")} />
      ) : tab === "riders" ? (
        <Riders canDecide={hasAny(roles, "staff_ops")} />
      ) : (
        <Decided canDecide={hasAny(roles, "staff_support", "staff_ops")} />
      )}
    </main>
  );
}

function OpenOrClosed({ value, onChange }: { value: "open" | "closed"; onChange: (v: "open" | "closed") => void }) {
  return (
    <div className="filters">
      <select aria-label="Cases" value={value} onChange={(e) => onChange(e.target.value as "open" | "closed")}>
        <option value="open">To check</option>
        <option value="closed">Closed</option>
      </select>
    </div>
  );
}

function Customers({ canDecide }: { canDecide: boolean }) {
  const { api } = useSession();
  const qc = useQueryClient();
  const [status, setStatus] = useState<"open" | "closed">("open");
  const [page, setPage] = useState(1);
  const key = ["risk", status, page];
  const list = useQuery({
    queryKey: key,
    queryFn: async () => {
      const { data, error } = await api.orders.GET("/v1/admin/risk", { params: { query: { status, limit: PAGE, offset: (page - 1) * PAGE } }, cache: "no-store" });
      if (!data) throw fail(error, "Could not load the queue");
      return data;
    },
  });
  // Optimistic: a closed case leaves the list at once and comes back if refused.
  const close = useMutation({
    mutationFn: async ({ id, note }: { id: string; note: string }) => {
      const { error } = await api.orders.POST("/v1/admin/risk/{id}/close", { params: { path: { id } }, body: { note } });
      if (error) throw fail(error, "Could not close the case");
    },
    onMutate: async ({ id }) => {
      await qc.cancelQueries({ queryKey: key });
      const before = qc.getQueryData<{ cases: RiskCase[]; has_more: boolean }>(key);
      if (before) qc.setQueryData(key, { ...before, cases: before.cases.filter((c) => c.id !== id) });
      return { before };
    },
    onError: (_e, _v, ctx) => qc.setQueryData(key, ctx?.before),
    onSettled: () => qc.invalidateQueries({ queryKey: ["risk"] }),
  });
  const d = list.data;
  return (
    <>
      <OpenOrClosed
        value={status}
        onChange={(v) => {
          setStatus(v);
          setPage(1);
        }}
      />
      <ErrorNote error={list.error ?? close.error} />
      {list.isPending && <p className="muted">Loading…</p>}
      {d?.cases.length === 0 && <Empty>{status === "open" ? "Nothing to check." : "No closed cases yet."}</Empty>}
      {d?.cases.map((c) => (
        <section key={c.id} className="panel">
          <h2>{KIND_LABEL[c.kind]}</h2>
          <p>{caseText(c)}</p>
          <Accounts accounts={c.accounts} canDecide={canDecide} />
          <p className="muted">
            Found {when(c.opened_at)}
            {c.decided_at && status === "closed" ? `, closed ${when(c.decided_at)}` : ""}
            {c.note ? `. Note: ${c.note}` : ""}
          </p>
          {canDecide && status === "open" && <CloseForm onClose={(note) => close.mutate({ id: c.id, note })} />}
        </section>
      ))}
      {d && (d.has_more || page > 1) && <Pager page={page} pageCount={d.has_more ? page + 1 : page} setPage={setPage} busy={list.isFetching} />}
    </>
  );
}

function CloseForm({ onClose }: { onClose: (note: string) => void }) {
  const [note, setNote] = useState("");
  return (
    <form
      className="filters"
      onSubmit={(e) => {
        e.preventDefault();
        onClose(note);
      }}
    >
      <input aria-label="Note for colleagues" placeholder="Note for colleagues (optional)" maxLength={300} value={note} onChange={(e) => setNote(e.target.value)} />
      <button className="btn btn-small">Close case</button>
    </form>
  );
}

/** Accounts with their numbers, and the buttons to limit, block or clear each. */
function Accounts({ accounts, canDecide }: { accounts: RiskAccount[]; canDecide: boolean }) {
  const { api } = useSession();
  const qc = useQueryClient();
  const [asking, setAsking] = useState<{ id: string; state: "limited" | "blocked" } | null>(null);
  const [note, setNote] = useState("");
  const set = useMutation({
    mutationFn: async ({ id, state, note }: { id: string; state: RiskState; note: string }) => {
      const { error } = await api.orders.PUT("/v1/admin/risk/accounts/{id}", { params: { path: { id } }, body: { state, note } });
      if (error) throw fail(error, "Could not save");
    },
    onSuccess: () => {
      setAsking(null);
      setNote("");
    },
    onSettled: () => Promise.all([qc.invalidateQueries({ queryKey: ["risk"] }), qc.invalidateQueries({ queryKey: ["risk-accounts"] })]),
  });
  // While saving, the row already shows the new state.
  const shown = (a: RiskAccount): RiskState => (set.isPending && set.variables.id === a.id ? set.variables.state : a.state);
  const save = (e: FormEvent) => {
    e.preventDefault();
    if (asking) set.mutate({ ...asking, note });
  };
  return (
    <>
      <ErrorNote error={set.error} />
      <table className="grid">
        <thead>
          <tr>
            <th>Customer</th>
            <th className="num">Orders</th>
            <th className="num">Spent</th>
            <th className="num">Refunds</th>
            <th className="num">Refunded</th>
            <th>Now</th>
            {canDecide && <th />}
          </tr>
        </thead>
        <tbody>
          {accounts.map((a) => (
            <tr key={a.id}>
              <td>
                {a.name || <span className="muted">No name</span>}
                <div className="muted">{a.phone}</div>
              </td>
              <td className="num">{a.orders}</td>
              <td className="num">{rupees(a.spent_paise)}</td>
              <td className="num">{a.refunds}</td>
              <td className="num">{rupees(a.refund_paise)}</td>
              <td>
                <Pill value={STATE[shown(a)].tone} label={STATE[shown(a)].label} />
                {a.note ? <div className="muted">{a.note}</div> : null}
              </td>
              {canDecide && (
                <td>
                  {asking?.id === a.id ? (
                    <form className="filters" onSubmit={save}>
                      <input autoFocus required aria-label="Why" placeholder="Why? Support will see this" maxLength={300} value={note} onChange={(e) => setNote(e.target.value)} />
                      <button className={asking.state === "blocked" ? "btn btn-small btn-danger" : "btn btn-small btn-primary"} disabled={set.isPending}>
                        {asking.state === "blocked" ? "Block" : "Limit"}
                      </button>
                      <button type="button" className="btn btn-small" onClick={() => setAsking(null)}>
                        Cancel
                      </button>
                    </form>
                  ) : (
                    <div className="actions">
                      {a.state !== "limited" && (
                        <button className="btn btn-small" disabled={set.isPending} onClick={() => setAsking({ id: a.id, state: "limited" })}>
                          Limit
                        </button>
                      )}
                      {a.state !== "blocked" && (
                        <button className="btn btn-small btn-danger" disabled={set.isPending} onClick={() => setAsking({ id: a.id, state: "blocked" })}>
                          Block
                        </button>
                      )}
                      {a.state !== "ok" && (
                        <button className="btn btn-small" disabled={set.isPending} onClick={() => set.mutate({ id: a.id, state: "ok", note: "" })}>
                          {a.state === "blocked" ? "Unblock" : "Remove limit"}
                        </button>
                      )}
                    </div>
                  )}
                </td>
              )}
            </tr>
          ))}
        </tbody>
      </table>
    </>
  );
}

function Decided({ canDecide }: { canDecide: boolean }) {
  const { api } = useSession();
  const [page, setPage] = useState(1);
  const list = useQuery({
    queryKey: ["risk-accounts", page],
    queryFn: async () => {
      const { data, error } = await api.orders.GET("/v1/admin/risk/accounts", { params: { query: { limit: PAGE, offset: (page - 1) * PAGE } }, cache: "no-store" });
      if (!data) throw fail(error, "Could not load the list");
      return data;
    },
  });
  const d = list.data;
  return (
    <>
      <p className="muted">
        Customers limited or blocked from this page. Accounts disabled by hand are under <Link href="/users">All users</Link>.
      </p>
      <ErrorNote error={list.error} />
      {d?.accounts.length === 0 ? <Empty>Nobody is limited or blocked.</Empty> : d ? <Accounts accounts={d.accounts} canDecide={canDecide} /> : null}
      {d && (d.has_more || page > 1) && <Pager page={page} pageCount={d.has_more ? page + 1 : page} setPage={setPage} busy={list.isFetching} />}
    </>
  );
}

function Riders({ canDecide }: { canDecide: boolean }) {
  const { api } = useSession();
  const qc = useQueryClient();
  const [status, setStatus] = useState<"open" | "closed">("open");
  const [page, setPage] = useState(1);
  const key = ["rider-risk", status, page];
  type List = { cases: RiderRisk[]; has_more: boolean };
  const list = useQuery({
    queryKey: key,
    queryFn: async () => {
      const { data, error } = await api.dispatch.GET("/v1/dispatch/admin/risk", { params: { query: { status, limit: PAGE, offset: (page - 1) * PAGE } }, cache: "no-store" });
      if (!data) throw fail(error, "Could not load the queue");
      return data;
    },
  });
  const change = (fn: (cases: RiderRisk[]) => RiderRisk[]) => async () => {
    await qc.cancelQueries({ queryKey: key });
    const before = qc.getQueryData<List>(key);
    if (before) qc.setQueryData<List>(key, { ...before, cases: fn(before.cases) });
    return { before };
  };
  const close = useMutation({
    mutationFn: async ({ id, note }: { id: string; note: string }) => {
      const { error } = await api.dispatch.POST("/v1/dispatch/admin/risk/{id}/close", { params: { path: { id } }, body: { note } });
      if (error) throw fail(error, "Could not close the case");
    },
    onMutate: ({ id }) => change((cases) => cases.filter((c) => c.id !== id))(),
    onError: (_e, _v, ctx) => qc.setQueryData(key, ctx?.before),
    onSettled: () => qc.invalidateQueries({ queryKey: ["rider-risk"] }),
  });
  const block = useMutation({
    mutationFn: async ({ riderID, blocked }: { riderID: string; blocked: boolean }) => {
      const { error } = await api.dispatch.PUT("/v1/dispatch/admin/risk/riders/{riderID}", { params: { path: { riderID } }, body: { blocked } });
      if (error) throw fail(error, "Could not save");
    },
    onMutate: ({ riderID, blocked }) => change((cases) => cases.map((c) => (c.rider_id === riderID ? { ...c, blocked } : c)))(),
    onError: (_e, _v, ctx) => qc.setQueryData(key, ctx?.before),
    onSettled: () => qc.invalidateQueries({ queryKey: ["rider-risk"] }),
  });
  const d = list.data;
  return (
    <>
      <OpenOrClosed
        value={status}
        onChange={(v) => {
          setStatus(v);
          setPage(1);
        }}
      />
      <ErrorNote error={list.error ?? close.error ?? block.error} />
      {list.isPending && <p className="muted">Loading…</p>}
      {d?.cases.length === 0 && <Empty>{status === "open" ? "No rider looks out of place." : "No closed cases yet."}</Empty>}
      {d?.cases.map((c) => (
        <section key={c.id} className="panel">
          <h2>
            {c.name || "Rider"} {c.phone}
          </h2>
          <p>
            <Pill value={c.blocked ? "failed" : "active"} label={c.blocked ? "Blocked" : "Can work"} /> {riderText(c)}
          </p>
          <p className="muted">
            First {when(c.first_at)}, last {when(c.last_at)}. Phones do lose their place between tall buildings; a fake GPS app is never an accident.
            {c.note ? ` Note: ${c.note}` : ""}
          </p>
          {canDecide && (
            <div className="actions">
              <button
                className={c.blocked ? "btn btn-small" : "btn btn-small btn-danger"}
                disabled={block.isPending}
                onClick={() => block.mutate({ riderID: c.rider_id, blocked: !c.blocked })}
              >
                {c.blocked ? "Unblock" : "Block rider"}
              </button>
              {status === "open" && <CloseForm onClose={(note) => close.mutate({ id: c.id, note })} />}
            </div>
          )}
        </section>
      ))}
      {d && (d.has_more || page > 1) && <Pager page={page} pageCount={d.has_more ? page + 1 : page} setPage={setPage} busy={list.isFetching} />}
    </>
  );
}
