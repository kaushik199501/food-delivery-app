"use client";

import type { ReconRun } from "@fd/api-client";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import Link from "next/link";
import { useState } from "react";

import { Empty, ErrorNote, Pager, Pill, rupees, when } from "@/components/ui";
import { kolkataYesterday, RECON_KIND } from "@/lib/payments";
import { useSession } from "@/lib/session";

const PAGE = 50;
type Tab = "payments" | "refunds" | "recon";

/** Money in and out: payment attempts, refunds, and the nightly check against the gateway. */
export default function PaymentsPage() {
  const [tab, setTab] = useState<Tab>("payments");
  return (
    <main>
      <h1>Payments</h1>
      <p className="muted">
        Every online payment attempt, every refund, and a nightly check (after 2 AM) that our records match the gateway&apos;s for the day before.
      </p>
      <div className="filters" role="tablist">
        {(
          [
            ["payments", "Payments"],
            ["refunds", "Refunds"],
            ["recon", "Daily check"],
          ] as const
        ).map(([k, label]) => (
          <button key={k} role="tab" aria-selected={tab === k} className="btn btn-small btn-chip" aria-pressed={tab === k} onClick={() => setTab(k)}>
            {label}
          </button>
        ))}
      </div>
      {tab === "payments" ? <PaymentsTab /> : tab === "refunds" ? <RefundsTab /> : <ReconTab />}
    </main>
  );
}

function OrderLink({ id }: { id: string }) {
  return (
    <Link href={`/orders/${id}`} className="code">
      {id.slice(0, 8)}
    </Link>
  );
}

function PaymentsTab() {
  const { api } = useSession();
  const [status, setStatus] = useState<"" | "created" | "captured" | "failed">("");
  const [page, setPage] = useState(1);
  const q = useQuery({
    queryKey: ["admin-payments", status, page],
    queryFn: async () => {
      const { data } = await api.orders.GET("/v1/admin/payments", {
        params: { query: { ...(status ? { status } : {}), limit: PAGE, offset: (page - 1) * PAGE } },
      });
      if (!data) throw new Error("Could not load payments");
      return data.payments;
    },
    placeholderData: (p) => p,
  });
  const list = q.data ?? [];
  return (
    <>
      <div className="filters">
        <label htmlFor="p-status">Status</label>
        <select
          id="p-status"
          value={status}
          onChange={(e) => {
            setStatus(e.target.value as typeof status);
            setPage(1);
          }}
        >
          <option value="">Any</option>
          <option value="captured">Paid</option>
          <option value="created">Started, not finished</option>
          <option value="failed">Failed</option>
        </select>
      </div>
      <ErrorNote error={q.error} />
      {list.length === 0 && !q.isPending ? (
        <Empty>No payments here yet.</Empty>
      ) : (
        <table className="grid">
          <thead>
            <tr>
              <th>When</th>
              <th>Order</th>
              <th className="num">Amount</th>
              <th>Status</th>
              <th>Method</th>
              <th>Gateway id</th>
            </tr>
          </thead>
          <tbody>
            {list.map((p) => (
              <tr key={p.id}>
                <td>{when(p.created_at)}</td>
                <td>
                  <OrderLink id={p.order_id} />
                </td>
                <td className="num">{rupees(p.amount_paise)}</td>
                <td>
                  <Pill value={p.status} label={p.status === "captured" ? "paid" : p.status === "created" ? "started" : "failed"} />
                  {p.failure_reason ? <div className="muted">{p.failure_reason}</div> : null}
                </td>
                <td>{p.method || "—"}</td>
                <td className="code muted">{p.provider_payment_id || "—"}</td>
              </tr>
            ))}
          </tbody>
        </table>
      )}
      <Pager page={page} pageCount={list.length === PAGE ? page + 1 : page} setPage={setPage} busy={q.isFetching} />
    </>
  );
}

function RefundsTab() {
  const { api } = useSession();
  const [status, setStatus] = useState<"" | "pending" | "processed" | "failed">("");
  const [page, setPage] = useState(1);
  const q = useQuery({
    queryKey: ["admin-refunds", status, page],
    queryFn: async () => {
      const { data } = await api.orders.GET("/v1/admin/refunds", {
        params: { query: { ...(status ? { status } : {}), limit: PAGE, offset: (page - 1) * PAGE } },
      });
      if (!data) throw new Error("Could not load refunds");
      return data.refunds;
    },
    placeholderData: (p) => p,
  });
  const list = q.data ?? [];
  return (
    <>
      <div className="filters">
        <label htmlFor="r-status">Status</label>
        <select
          id="r-status"
          value={status}
          onChange={(e) => {
            setStatus(e.target.value as typeof status);
            setPage(1);
          }}
        >
          <option value="">Any</option>
          <option value="pending">Waiting to send</option>
          <option value="processed">Sent</option>
          <option value="failed">Failed (needs a person)</option>
        </select>
      </div>
      <p className="muted">Refunds to the original payment are sent to the gateway every 30 seconds and retried with growing gaps; after 10 failed tries they show as failed here.</p>
      <ErrorNote error={q.error} />
      {list.length === 0 && !q.isPending ? (
        <Empty>No refunds here.</Empty>
      ) : (
        <table className="grid">
          <thead>
            <tr>
              <th>When</th>
              <th>Order</th>
              <th className="num">Amount</th>
              <th>To</th>
              <th>Status</th>
              <th>Why</th>
            </tr>
          </thead>
          <tbody>
            {list.map((r) => (
              <tr key={r.id}>
                <td>{when(r.created_at)}</td>
                <td>
                  <OrderLink id={r.order_id} />
                </td>
                <td className="num">{rupees(r.amount_paise)}</td>
                <td>{r.destination === "wallet" ? "Wallet" : "Original payment"}</td>
                <td>
                  <Pill value={r.status} label={r.status === "processed" ? "sent" : r.status === "pending" ? "waiting" : "failed"} />
                  {r.status !== "processed" && r.attempts ? <div className="muted">{r.attempts} tries</div> : null}
                  {r.last_error ? <div className="muted">{r.last_error}</div> : null}
                </td>
                <td>{r.reason}</td>
              </tr>
            ))}
          </tbody>
        </table>
      )}
      <Pager page={page} pageCount={list.length === PAGE ? page + 1 : page} setPage={setPage} busy={q.isFetching} />
    </>
  );
}

function ReconTab() {
  const { api } = useSession();
  const qc = useQueryClient();
  const [day, setDay] = useState(() => kolkataYesterday());
  const [today] = useState(() => kolkataYesterday(new Date(Date.now() + 86400_000)));
  const [open, setOpen] = useState<string | null>(null);

  const runs = useQuery({
    queryKey: ["admin-recon"],
    queryFn: async () => {
      const { data } = await api.orders.GET("/v1/admin/payments/recon");
      if (!data) throw new Error("Could not load checks");
      return data.runs;
    },
  });
  const detail = useQuery({
    queryKey: ["admin-recon", open],
    queryFn: async () => {
      const { data, error } = await api.orders.GET("/v1/admin/payments/recon/{day}", { params: { path: { day: open! } } });
      if (!data) throw new Error(error?.error.message ?? "Could not load the day");
      return data;
    },
    enabled: !!open,
  });
  const run = useMutation({
    mutationFn: async (d: string) => {
      const { data, error } = await api.orders.POST("/v1/admin/payments/recon/{day}", { params: { path: { day: d } } });
      if (!data) throw new Error(error?.error.message ?? "Could not run the check");
      return data;
    },
    onSuccess: (r) => {
      qc.setQueryData(["admin-recon", r.day], r);
      setOpen(r.day);
      void qc.invalidateQueries({ queryKey: ["admin-recon"], exact: true });
    },
  });

  return (
    <>
      <form
        className="filters"
        onSubmit={(e) => {
          e.preventDefault();
          run.mutate(day);
        }}
      >
        <label htmlFor="r-day">Day</label>
        <input id="r-day" type="date" value={day} max={today} onChange={(e) => setDay(e.target.value)} />
        <button className="btn btn-primary btn-small" disabled={!day || run.isPending}>
          {run.isPending ? "Checking…" : "Check this day now"}
        </button>
      </form>
      <ErrorNote error={runs.error ?? run.error} />
      {(runs.data ?? []).length === 0 && !runs.isPending ? (
        <Empty>No days checked yet. The first check runs tonight after 2 AM, or check a day now.</Empty>
      ) : (
        <table className="grid">
          <thead>
            <tr>
              <th>Day</th>
              <th className="num">Ours</th>
              <th className="num">Gateway</th>
              <th className="num">Matched</th>
              <th>Result</th>
              <th>Checked</th>
            </tr>
          </thead>
          <tbody>
            {(runs.data ?? []).map((r: ReconRun) => (
              <tr key={r.day} aria-selected={open === r.day}>
                <td>
                  <button className="btn-plain" onClick={() => setOpen(open === r.day ? null : r.day)}>
                    {r.day}
                  </button>
                </td>
                <td className="num">
                  {r.ours_count} · {rupees(r.ours_paise)}
                </td>
                <td className="num">
                  {r.theirs_count} · {rupees(r.theirs_paise)}
                </td>
                <td className="num">{r.matched}</td>
                <td>{r.mismatches ? <Pill value="bad" label={`${r.mismatches} to look at`} /> : <Pill value="ok" label="all match" />}</td>
                <td className="muted">{when(r.ran_at)}</td>
              </tr>
            ))}
          </tbody>
        </table>
      )}
      {open && detail.data ? (
        <section className="panel" style={{ marginTop: 16 }}>
          <h2 style={{ marginTop: 0 }}>{open}</h2>
          {(detail.data.items ?? []).length === 0 ? (
            <p className="muted">Every payment matches the gateway.</p>
          ) : (
            <table className="grid">
              <thead>
                <tr>
                  <th>Problem</th>
                  <th>Order</th>
                  <th>Gateway id</th>
                  <th className="num">Ours</th>
                  <th className="num">Gateway</th>
                </tr>
              </thead>
              <tbody>
                {(detail.data.items ?? []).map((i) => (
                  <tr key={`${i.kind}-${i.provider_payment_id}`}>
                    <td>
                      {RECON_KIND[i.kind]?.label ?? i.kind}
                      <div className="muted">{RECON_KIND[i.kind]?.hint}</div>
                    </td>
                    <td>{i.order_id ? <OrderLink id={i.order_id} /> : "—"}</td>
                    <td className="code">{i.provider_payment_id}</td>
                    <td className="num">{i.ours_paise !== undefined ? rupees(i.ours_paise) : "—"}</td>
                    <td className="num">{i.theirs_paise !== undefined ? rupees(i.theirs_paise) : "—"}</td>
                  </tr>
                ))}
              </tbody>
            </table>
          )}
        </section>
      ) : null}
    </>
  );
}
