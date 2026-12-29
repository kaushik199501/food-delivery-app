"use client";

import type { FinanceSettings, Payout } from "@fd/api-client";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { useState, type FormEvent } from "react";

import { RiderPayouts } from "@/components/RiderPayouts";
import { Empty, ErrorNote, Pill, rupees } from "@/components/ui";
import { bpsToPercent, istDate, lastWeek, percentToBps, utrProblem, week, weekLabel, weekOver } from "@/lib/finance";
import { useSession } from "@/lib/session";

type Tab = "payouts" | "riders" | "tax" | "settings";

const STATUS_LABEL: Record<Payout["status"], string> = { ready: "ready to send", sending: "sending", paid: "paid", failed: "failed" };

function apiError(error: unknown, fallback: string): Error {
  return new Error((error as { error?: { message?: string } } | undefined)?.error?.message ?? fallback);
}

function save(blob: Blob, name: string) {
  const url = URL.createObjectURL(blob);
  const a = document.createElement("a");
  a.href = url;
  a.download = name;
  document.body.appendChild(a);
  a.click();
  a.remove();
  setTimeout(() => URL.revokeObjectURL(url), 10_000);
}

/** Money out to restaurants and the figures the accountant needs (#25). */
export default function FinancePage() {
  const [tab, setTab] = useState<Tab>("payouts");
  return (
    <main>
      <h1>Finance</h1>
      <div className="filters" role="tablist">
        {(
          [
            ["payouts", "Restaurant payouts"],
            ["riders", "Rider payouts"],
            ["tax", "GST, TDS and exports"],
            ["settings", "Company and tax settings"],
          ] as const
        ).map(([k, label]) => (
          <button key={k} role="tab" aria-selected={tab === k} aria-pressed={tab === k} className="btn btn-small btn-chip" onClick={() => setTab(k)}>
            {label}
          </button>
        ))}
      </div>
      {tab === "payouts" ? <PayoutsTab /> : tab === "riders" ? <RiderPayouts /> : tab === "tax" ? <TaxTab /> : <FinanceSettingsForm />}
    </main>
  );
}

function PayoutsTab() {
  const { api } = useSession();
  const qc = useQueryClient();
  const [monday, setMonday] = useState(lastWeek);
  const [note, setNote] = useState("");
  const [paying, setPaying] = useState<Payout | null>(null);
  const key = ["payouts", monday];
  const list = useQuery({
    queryKey: key,
    queryFn: async () => {
      const { data, error } = await api.ledger.GET("/v1/ledger/admin/payouts", { params: { query: { week: monday } }, cache: "no-store" });
      if (!data) throw apiError(error, "Could not load payouts");
      return data.payouts;
    },
  });
  const run = useMutation({
    mutationFn: async () => {
      const { data, error } = await api.ledger.POST("/v1/ledger/admin/payout-runs", { body: { week: monday } });
      if (!data) throw apiError(error, "Could not make payouts");
      return data;
    },
    onSuccess: (r) =>
      setNote(
        r.payouts === 0
          ? `Nothing to pay for this week.${r.carried ? ` ${r.carried} restaurant(s) owe more than they earned; carried to next week.` : ""}`
          : `Made ${r.payouts} payout(s), ${rupees(r.pay_paise)} in all.${r.carried ? ` ${r.carried} carried to next week.` : ""} Check them, then send.`,
      ),
    onSettled: () => qc.invalidateQueries({ queryKey: key }),
  });
  const send = useMutation({
    mutationFn: async (p: Payout | null) => {
      const res = p
        ? await api.ledger.POST("/v1/ledger/admin/payouts/{payoutID}/send", { params: { path: { payoutID: p.id } } })
        : await api.ledger.POST("/v1/ledger/admin/payouts/send", {});
      if (!res.data) throw apiError(res.error, "Could not send");
      return res.data;
    },
    // Optimistic: rows show "sending" until the bank answers.
    onMutate: async (p) => {
      await qc.cancelQueries({ queryKey: key });
      const before = qc.getQueryData<Payout[]>(key);
      qc.setQueryData<Payout[]>(key, (rows) => rows?.map((r) => ((p ? r.id === p.id : r.status === "ready") ? { ...r, status: "sending" } : r)));
      return { before };
    },
    onError: (_e, _p, ctx) => qc.setQueryData(key, ctx?.before),
    onSuccess: (r) => setNote(`${r.paid} paid (${rupees(r.paid_paise)})${r.failed ? `, ${r.failed} failed: see the reason on each` : ""}.`),
    onSettled: () => qc.invalidateQueries({ queryKey: key }),
  });

  async function invoice(p: Payout) {
    const res = await api.ledger.GET("/v1/ledger/payouts/{payoutID}/invoice.pdf", { params: { path: { payoutID: p.id } }, parseAs: "blob", cache: "no-store" });
    if (res.data instanceof Blob) save(res.data, `invoice-${p.invoice_no.replaceAll("/", "-")}.pdf`);
    else setNote("Could not download the invoice.");
  }

  const rows = list.data ?? [];
  const ready = rows.filter((r) => r.status === "ready").length;
  const total = (k: keyof Payout) => rows.reduce((s, r) => s + (r[k] as number), 0);
  return (
    <>
      <p className="muted">
        Every Monday from 6 am the payouts for last week (Monday to Sunday) are made automatically, unless switched off in settings. Each payout is the restaurant&apos;s
        food sales less commission and its GST, plus or minus failed orders and penalties, less TDS. Each one is also the commission invoice to the restaurant.
      </p>
      <div className="filters">
        <button className="btn btn-small" onClick={() => setMonday(week(monday, -1).start)} aria-label="Previous week">
          ‹
        </button>
        <strong>{weekLabel(monday)}</strong>
        <button className="btn btn-small" onClick={() => setMonday(week(monday, 1).start)} disabled={week(monday, 1).start > istDate()} aria-label="Next week">
          ›
        </button>
        {!weekOver(monday) ? (
          <span className="muted">This week isn&apos;t over yet.</span>
        ) : rows.length === 0 && !list.isPending ? (
          <button className="btn btn-small" disabled={run.isPending} onClick={() => run.mutate()}>
            {run.isPending ? "Making…" : "Make payouts for this week"}
          </button>
        ) : null}
        {ready > 0 && (
          <button className="btn btn-small btn-primary" disabled={send.isPending} onClick={() => send.mutate(null)}>
            Send {ready} to the bank
          </button>
        )}
      </div>
      <ErrorNote error={list.error ?? run.error ?? send.error} />
      {note && <p className="ok-text" role="status">{note}</p>}
      {paying && <MarkPaid payout={paying} onDone={() => setPaying(null)} queryKey={key} />}
      {rows.length === 0 && !list.isPending ? (
        <Empty>No payouts for this week yet.</Empty>
      ) : (
        <table className="grid">
          <thead>
            <tr>
              <th>Restaurant</th>
              <th className="num">Orders</th>
              <th className="num">Food sold</th>
              <th className="num">Commission + GST</th>
              <th className="num">Ads + GST</th>
              <th className="num">Adjustments</th>
              <th className="num">TDS</th>
              <th className="num">Pay</th>
              <th>Status</th>
              <th />
            </tr>
          </thead>
          <tbody>
            {rows.map((p) => (
              <tr key={p.id}>
                <td>
                  {p.restaurant_name}
                  <div className="muted code">{p.invoice_no}</div>
                </td>
                <td className="num">{p.orders}</td>
                <td className="num">{rupees(p.food_paise)}</td>
                <td className="num">{rupees(p.commission_paise + p.commission_gst_paise)}</td>
                <td className="num">{p.ads_paise ? rupees(p.ads_paise + p.ads_gst_paise) : "—"}</td>
                <td className="num">{p.adjustments_paise ? rupees(p.adjustments_paise) : "—"}</td>
                <td className="num">
                  {rupees(p.tds_paise)}
                  {!p.has_pan && <div className="muted">no PAN: 5%</div>}
                </td>
                <td className="num">
                  <strong>{rupees(p.pay_paise)}</strong>
                </td>
                <td>
                  <Pill value={p.status} label={STATUS_LABEL[p.status]} />
                  {p.reference && <div className="muted code">{p.reference}</div>}
                  {p.failure && <div className="bad-text">{p.failure}</div>}
                </td>
                <td className="actions">
                  <button className="btn btn-small" onClick={() => void invoice(p)}>
                    Invoice
                  </button>
                  {p.status === "failed" && (
                    <button className="btn btn-small" disabled={send.isPending} onClick={() => send.mutate(p)}>
                      Retry
                    </button>
                  )}
                  {p.status !== "paid" && (
                    <button className="btn btn-small" onClick={() => setPaying(p)}>
                      Mark paid…
                    </button>
                  )}
                </td>
              </tr>
            ))}
          </tbody>
          {rows.length > 1 && (
            <tfoot>
              <tr>
                <th>Total</th>
                <th className="num">{total("orders")}</th>
                <th className="num">{rupees(total("food_paise"))}</th>
                <th className="num">{rupees(total("commission_paise") + total("commission_gst_paise"))}</th>
                <th className="num">{rupees(total("ads_paise") + total("ads_gst_paise"))}</th>
                <th className="num">{rupees(total("adjustments_paise"))}</th>
                <th className="num">{rupees(total("tds_paise"))}</th>
                <th className="num">{rupees(total("pay_paise"))}</th>
                <th colSpan={2} />
              </tr>
            </tfoot>
          )}
        </table>
      )}
    </>
  );
}

function MarkPaid({ payout, onDone, queryKey }: { payout: Payout; onDone: () => void; queryKey: unknown[] }) {
  const { api } = useSession();
  const qc = useQueryClient();
  const [ref, setRef] = useState("");
  const [problem, setProblem] = useState("");
  const mark = useMutation({
    mutationFn: async () => {
      const { data, error } = await api.ledger.POST("/v1/ledger/admin/payouts/{payoutID}/mark-paid", { params: { path: { payoutID: payout.id } }, body: { reference: ref.trim() } });
      if (!data) throw apiError(error, "Could not mark it paid");
    },
    onMutate: () => {
      const before = qc.getQueryData<Payout[]>(queryKey);
      qc.setQueryData<Payout[]>(queryKey, (rows) => rows?.map((r) => (r.id === payout.id ? { ...r, status: "paid", reference: ref.trim(), failure: undefined } : r)));
      return { before };
    },
    onError: (_e, _v, ctx) => qc.setQueryData(queryKey, ctx?.before),
    onSuccess: onDone,
    onSettled: () => qc.invalidateQueries({ queryKey }),
  });
  function submit(e: FormEvent) {
    e.preventDefault();
    const p = utrProblem(ref);
    if (p) return setProblem(p);
    setProblem("");
    mark.mutate();
  }
  return (
    <form className="panel" onSubmit={submit}>
      <h2>
        Paid {rupees(payout.pay_paise)} to {payout.restaurant_name} outside the app?
      </h2>
      <p className="muted">
        Use this when you sent the money yourself (for example a bank transfer){payout.bank_account_last4 ? ` to the account ending ${payout.bank_account_last4}` : ""}. It is booked in
        the ledger as paid.
      </p>
      <ErrorNote error={mark.error} />
      <label className="field">
        <span>Bank reference (UTR)</span>
        <input value={ref} onChange={(e) => setRef(e.target.value)} maxLength={40} autoFocus />
        {problem && <small className="bad-text">{problem}</small>}
      </label>
      <div className="actions">
        <button className="btn btn-primary" disabled={mark.isPending}>
          {mark.isPending ? "Saving…" : "Mark paid"}
        </button>
        <button type="button" className="btn" onClick={onDone}>
          Cancel
        </button>
      </div>
    </form>
  );
}

function TaxTab() {
  const { api } = useSession();
  const [month, setMonth] = useState(() => istDate().slice(0, 7));
  const [from, setFrom] = useState(() => `${istDate().slice(0, 7)}-01`);
  const [to, setTo] = useState(istDate);
  const [problem, setProblem] = useState("");
  const sum = useQuery({
    queryKey: ["finance-summary", month],
    queryFn: async () => {
      const { data, error } = await api.ledger.GET("/v1/ledger/admin/summary", { params: { query: { month } }, cache: "no-store" });
      if (!data) throw apiError(error, "Could not load the summary");
      return data;
    },
    enabled: /^\d{4}-\d{2}$/.test(month),
  });
  async function exportCsv(kind: "sales" | "payouts") {
    setProblem("");
    const opts = { params: { query: { from, to } }, parseAs: "blob" as const, cache: "no-store" as const };
    const res =
      kind === "sales" ? await api.ledger.GET("/v1/ledger/admin/exports/sales.csv", opts) : await api.ledger.GET("/v1/ledger/admin/exports/payouts.csv", opts);
    if (res.data instanceof Blob) save(res.data, `${kind}-${from}-to-${to}.csv`);
    else setProblem(apiError(res.error, "Could not export").message);
  }
  const s = sum.data;
  const rows: [string, number | undefined, string?][] = [
    ["Food sold through us", s?.food_paise, `${s?.orders ?? 0} orders`],
    ["GST on food, paid by us under section 9(5)", s?.food_gst_paise, "5%, reported by us as the e-commerce operator"],
    ["GST on our delivery and platform fees", s?.fees_gst_paise, "18%"],
    ["Commission charged to restaurants", s?.commission_paise],
    ["GST on commission", s?.commission_gst_paise, "18%; on the commission invoices"],
    ["Ads charged to restaurants", s?.ads_paise],
    ["GST on ads", s?.ads_gst_paise, "18%; on the same invoices"],
    ["All GST to pay", s?.total_gst_paise],
    ["TDS withheld from payouts (income tax)", s?.tds_paise, `${s?.payouts ?? 0} payouts this month; deposit by the 7th of next month`],
    ["TCS withheld (GST)", s?.tcs_paise],
    ["Paid to restaurants", s?.paid_paise],
  ];
  return (
    <>
      <section className="panel">
        <h2>Month summary</h2>
        <p className="muted">From delivered orders and payouts in the ledger. Give these to the accountant with the exports below; they file the returns.</p>
        <label className="field" style={{ maxWidth: 220 }}>
          <span>Month</span>
          <input type="month" value={month} onChange={(e) => setMonth(e.target.value)} />
        </label>
        <ErrorNote error={sum.error} />
        <table className="grid">
          <tbody>
            {rows.map(([label, v, note]) => (
              <tr key={label}>
                <td>
                  {label}
                  {note && <div className="muted">{note}</div>}
                </td>
                <td className="num">{v === undefined ? "…" : rupees(v)}</td>
              </tr>
            ))}
          </tbody>
        </table>
      </section>
      <section className="panel">
        <h2>Exports for the accountant (CSV)</h2>
        <p className="muted">Up to 92 days at a time. Sales has one line per delivered order, failed-order payment or penalty; payouts has one line per commission invoice with CGST, SGST or IGST.</p>
        <div className="form-grid">
          <label className="field">
            <span>From</span>
            <input type="date" value={from} onChange={(e) => setFrom(e.target.value)} />
          </label>
          <label className="field">
            <span>To</span>
            <input type="date" value={to} onChange={(e) => setTo(e.target.value)} />
          </label>
        </div>
        {problem && <p className="bad-text">{problem}</p>}
        <div className="actions">
          <button className="btn" onClick={() => void exportCsv("sales")}>
            Download sales
          </button>
          <button className="btn" onClick={() => void exportCsv("payouts")}>
            Download payouts and invoices
          </button>
        </div>
      </section>
    </>
  );
}

type Text = Exclude<keyof FinanceSettings, "tds_bps" | "tds_no_pan_bps" | "tcs_bps" | "auto_run" | "auto_send">;
const TEXT_FIELDS: { key: Text; label: string; hint?: string }[] = [
  { key: "company_name", label: "Company name on invoices" },
  { key: "address", label: "Registered address" },
  { key: "gstin", label: "Our GSTIN", hint: "Must start with the state code" },
  { key: "pan", label: "Our PAN" },
  { key: "state_code", label: "GST state code", hint: "19 is West Bengal. Restaurants registered in another state are charged IGST." },
  { key: "invoice_prefix", label: "Invoice number prefix", hint: "Invoices are numbered PREFIX/2627/000001, one series per financial year" },
  { key: "sac", label: "SAC code for commission", hint: "Ask the accountant to confirm" },
];
const RATE_FIELDS: { key: "tds_bps" | "tds_no_pan_bps" | "tcs_bps"; label: string; hint: string }[] = [
  { key: "tds_bps", label: "TDS with a PAN", hint: "Income tax on e-commerce sales, on the food sold. 0.1% today." },
  { key: "tds_no_pan_bps", label: "TDS without a PAN", hint: "5% today" },
  { key: "tcs_bps", label: "GST TCS", hint: "0: restaurant food is taxed under section 9(5), so TCS doesn't apply" },
];

function FinanceSettingsForm() {
  const { api } = useSession();
  const qc = useQueryClient();
  const q = useQuery({
    queryKey: ["finance-settings"],
    queryFn: async () => {
      const { data, error } = await api.ledger.GET("/v1/ledger/admin/finance", { cache: "no-store" });
      if (!data) throw apiError(error, "Could not load settings");
      return data;
    },
  });
  const [edits, setEdits] = useState<Record<string, string | boolean>>({});
  const [problem, setProblem] = useState("");
  const [saved, setSaved] = useState(false);
  const saveIt = useMutation({
    mutationFn: async (body: Partial<FinanceSettings>) => {
      const { data, error } = await api.ledger.PUT("/v1/ledger/admin/finance", { body });
      if (!data) throw apiError(error, "Could not save");
      return data;
    },
    onSuccess: (d) => {
      qc.setQueryData(["finance-settings"], d);
      setEdits({});
      setSaved(true);
    },
  });
  const d = q.data;
  const text = (k: Text) => (edits[k] as string | undefined) ?? d?.[k] ?? "";
  const rate = (k: (typeof RATE_FIELDS)[number]["key"]) => (edits[k] as string | undefined) ?? (d ? bpsToPercent(d[k]) : "");
  const flag = (k: "auto_run" | "auto_send") => (edits[k] as boolean | undefined) ?? d?.[k] ?? false;
  const set = (k: string, v: string | boolean) => {
    setSaved(false);
    setEdits((e) => ({ ...e, [k]: v }));
  };
  function submit(e: FormEvent) {
    e.preventDefault();
    const body: Partial<FinanceSettings> = { auto_run: flag("auto_run"), auto_send: flag("auto_send") };
    for (const f of TEXT_FIELDS) body[f.key] = text(f.key).trim();
    for (const f of RATE_FIELDS) {
      const v = percentToBps(rate(f.key));
      if (typeof v === "string") return setProblem(`${f.label}: ${v}`);
      body[f.key] = v;
    }
    setProblem("");
    saveIt.mutate(body);
  }
  return (
    <form className="panel" onSubmit={submit}>
      <h2>Company and tax settings</h2>
      <p className="muted">Printed on every commission invoice. Fill these in before the first real payout.</p>
      <ErrorNote error={q.error ?? saveIt.error} />
      <div className="form-grid">
        {TEXT_FIELDS.map((f) => (
          <label key={f.key} className="field">
            <span>{f.label}</span>
            <input value={text(f.key)} onChange={(e) => set(f.key, e.target.value)} required={f.key === "company_name" || f.key === "state_code"} />
            {f.hint && <small className="muted">{f.hint}</small>}
          </label>
        ))}
        {RATE_FIELDS.map((f) => (
          <label key={f.key} className="field">
            <span>{f.label}</span>
            <span className="with-unit">
              <input inputMode="decimal" value={rate(f.key)} onChange={(e) => set(f.key, e.target.value)} required />
              <span className="unit">%</span>
            </span>
            <small className="muted">{f.hint}</small>
          </label>
        ))}
      </div>
      <label className="check" style={{ display: "flex", margin: "8px 0" }}>
        <input type="checkbox" checked={flag("auto_run")} onChange={(e) => set("auto_run", e.target.checked)} /> Make last week&apos;s payouts every Monday at 6 am
      </label>
      <label className="check" style={{ display: "flex", margin: "8px 0" }}>
        <input type="checkbox" checked={flag("auto_send")} onChange={(e) => set("auto_send", e.target.checked)} /> Send them to the bank straight away (otherwise check
        them and press Send)
      </label>
      {problem && <p className="bad-text">{problem}</p>}
      <div className="actions">
        <button className="btn btn-primary" disabled={saveIt.isPending || !d}>
          {saveIt.isPending ? "Saving…" : "Save"}
        </button>
        {saved && <span className="ok-text">Saved.</span>}
      </div>
    </form>
  );
}
