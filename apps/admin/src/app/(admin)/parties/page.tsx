"use client";

import type { Party, PartyRules, PartyStatus } from "@fd/api-client";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import Link from "next/link";
import { type FormEvent, useState } from "react";

import { Empty, ErrorNote, Pager, Pill, rupees, when } from "@/components/ui";
import { hasAny } from "@/lib/access";
import { useSession } from "@/lib/session";

const PAGE = 25;
const STATUSES: [PartyStatus, string, string][] = [
  ["requested", "Waiting for a price", "pending"],
  ["quoted", "Price sent", "sending"],
  ["confirmed", "Booked, rest unpaid", "pending"],
  ["paid", "Booked and paid", "paid"],
  ["started", "With the kitchen", "ok"],
  ["declined", "Restaurant said no", "bad"],
  ["cancelled", "Cancelled", "cancelled"],
  ["expired", "Ran out of time", "bad"],
];
const status = (s: PartyStatus) => {
  const [, label, tone] = STATUSES.find(([k]) => k === s)!;
  return <Pill value={tone} label={label} />;
};

/** Party orders: what is booked, and the rules every restaurant's parties follow. */
export default function PartiesPage() {
  const { api, tokens } = useSession();
  const roles = tokens?.user.roles ?? [];
  const canCancel = hasAny(roles, "staff_support", "staff_ops");
  const [filter, setFilter] = useState<PartyStatus | "">("");
  const [page, setPage] = useState(1);
  const list = useQuery({
    queryKey: ["admin-parties", filter, page],
    placeholderData: (old) => old,
    queryFn: async () => {
      const { data } = await api.orders.GET("/v1/admin/parties", { params: { query: { limit: PAGE, offset: (page - 1) * PAGE, ...(filter ? { status: filter } : {}) } } });
      if (!data) throw new Error("Could not load the party orders");
      return data;
    },
  });
  const d = list.data;
  return (
    <main>
      <h1>Party orders</h1>
      <p className="muted">
        A customer asks a restaurant for a price for 10 or more people on a later day, pays a deposit to book, and the rest before the day. Our riders don&apos;t carry these: the
        customer collects, or the restaurant brings it.
      </p>
      <div className="field" style={{ maxWidth: 260 }}>
        <label htmlFor="p-status">Show</label>
        <select
          id="p-status"
          value={filter}
          onChange={(e) => {
            setFilter(e.target.value as PartyStatus | "");
            setPage(1);
          }}
        >
          <option value="">All</option>
          {STATUSES.map(([k, label]) => (
            <option key={k} value={k}>
              {label}
            </option>
          ))}
        </select>
      </div>
      {list.isLoading && <p className="muted">Loading…</p>}
      {list.isError && <ErrorNote error={list.error} />}
      {d && !d.parties.length && <Empty>No party orders here.</Empty>}
      {d && d.parties.length > 0 && (
        <>
          <table className="grid">
            <thead>
              <tr>
                <th>Party</th>
                <th>Restaurant</th>
                <th>Price</th>
                <th>Paid</th>
                <th>Status</th>
                <th />
              </tr>
            </thead>
            <tbody>
              {d.parties.map((p) => (
                <Row key={p.id} p={p} canCancel={canCancel} />
              ))}
            </tbody>
          </table>
          <Pager page={page} pageCount={d.has_more ? page + 1 : page} setPage={setPage} busy={list.isFetching} />
        </>
      )}
      {d && <Rules rules={d.rules} canEdit={hasAny(roles)} />}
    </main>
  );
}

function Row({ p, canCancel }: { p: Party; canCancel: boolean }) {
  const { api } = useSession();
  const qc = useQueryClient();
  const [asking, setAsking] = useState(false);
  const [reason, setReason] = useState("");
  const cancel = useMutation({
    mutationFn: async () => {
      const { error } = await api.orders.POST("/v1/admin/parties/{id}/cancel", { params: { path: { id: p.id } }, body: { reason } });
      if (error) throw new Error(error.error.message);
    },
    onSuccess: async () => {
      setAsking(false);
      await qc.invalidateQueries({ queryKey: ["admin-parties"] });
    },
  });
  const open = ["requested", "quoted", "confirmed", "paid"].includes(p.status);
  return (
    <tr>
      <td>
        <strong>{when(p.event_at)}</strong>, {p.guests} people
        <div className="muted">
          {p.code}, {p.fulfilment === "restaurant" ? `brought to ${p.address}` : "collected"}
        </div>
      </td>
      <td>
        <Link href={`/restaurants/${p.restaurant_id}`}>{p.restaurant_name}</Link>
      </td>
      <td>{p.quote ? rupees(p.quote.bill.total_paise) : "–"}</td>
      <td>
        {rupees(p.paid_paise)}
        {p.refund_paise ? <div className="muted">{rupees(p.refund_paise)} refunded</div> : null}
      </td>
      <td>
        {status(p.status)}
        {p.close_reason && <div className="muted">{p.close_reason}</div>}
      </td>
      <td>
        {p.order_id && <Link href={`/orders/${p.order_id}`}>Order</Link>}
        {open && canCancel && !asking && (
          <button className="btn btn-small" onClick={() => setAsking(true)}>
            Cancel
          </button>
        )}
        {asking && (
          <form
            onSubmit={(e) => {
              e.preventDefault();
              cancel.mutate();
            }}
          >
            <div className="field">
              <label htmlFor={`why-${p.id}`}>Why? The customer sees this{p.paid_paise ? ` and gets ${rupees(p.paid_paise)} back` : ""}.</label>
              <input id={`why-${p.id}`} autoFocus maxLength={300} value={reason} onChange={(e) => setReason(e.target.value)} />
            </div>
            {cancel.isError && <ErrorNote error={cancel.error} />}
            <div className="row">
              <button className="btn btn-small btn-danger" disabled={cancel.isPending || reason.trim().length < 3}>
                Cancel the party
              </button>
              <button type="button" className="btn btn-small" onClick={() => setAsking(false)}>
                Keep it
              </button>
            </div>
          </form>
        )}
      </td>
    </tr>
  );
}

type NumberRule = Exclude<keyof PartyRules, "enabled">;
const FIELDS: [NumberRule, string, number, number][] = [
  ["deposit_percent", "Deposit (% of the price)", 5, 100],
  ["free_cancel_hours", "Free cancelling until (hours before)", 6, 336],
  ["balance_due_hours", "Rest is due (hours before)", 6, 168],
  ["reply_hours", "Restaurant must answer within (hours)", 1, 72],
  ["quote_hours", "A price is good for (hours)", 1, 168],
  ["max_ahead_days", "Can be booked ahead (days)", 7, 365],
];

function Rules({ rules, canEdit }: { rules: PartyRules; canEdit: boolean }) {
  const { api } = useSession();
  const qc = useQueryClient();
  const start = () => ({ enabled: rules.enabled, n: Object.fromEntries(FIELDS.map(([k]) => [k, String(rules[k])])) as Record<NumberRule, string> });
  const [form, setForm] = useState<ReturnType<typeof start> | null>(null); // null: as saved
  const f = form ?? start();
  const save = useMutation({
    mutationFn: async () => {
      const body = { enabled: f.enabled, ...Object.fromEntries(FIELDS.map(([k]) => [k, Number(f.n[k])])) } as PartyRules;
      const { error } = await api.orders.PUT("/v1/admin/settings/party", { body });
      if (error) throw new Error(Object.values(error.error.fields ?? {})[0] ?? error.error.message);
    },
    onSuccess: async () => {
      await qc.invalidateQueries({ queryKey: ["admin-parties"] });
      setForm(null);
    },
  });
  return (
    <form
      className="panel"
      style={{ maxWidth: 680, marginTop: 24 }}
      onSubmit={(e: FormEvent) => {
        e.preventDefault();
        save.mutate();
      }}
    >
      <h2 style={{ marginTop: 0 }}>Rules</h2>
      <p className="muted">Changes apply to prices sent from now on. A deposit that is kept goes to the restaurant.</p>
      <label className="check" style={{ marginBottom: 14 }}>
        <input type="checkbox" disabled={!canEdit} checked={f.enabled} onChange={(e) => setForm({ ...f, enabled: e.target.checked })} />
        Restaurants can take party orders
      </label>
      <div style={{ display: "grid", gridTemplateColumns: "repeat(auto-fit, minmax(220px, 1fr))", gap: "0 12px", alignItems: "end" }}>
        {FIELDS.map(([k, label, min, max]) => (
          <div className="field" key={k}>
            <label htmlFor={`rule-${k}`}>{label}</label>
            <input
              id={`rule-${k}`}
              type="number"
              required
              min={min}
              max={max}
              disabled={!canEdit}
              value={f.n[k]}
              onChange={(e) => setForm({ ...f, n: { ...f.n, [k]: e.target.value } })}
            />
          </div>
        ))}
      </div>
      {save.isError && <ErrorNote error={save.error} />}
      {canEdit && (
        <button className="btn btn-primary" disabled={!form || save.isPending}>
          {save.isPending ? "Saving…" : "Save rules"}
        </button>
      )}
    </form>
  );
}
