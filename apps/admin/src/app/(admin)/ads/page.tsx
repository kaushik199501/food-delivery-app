"use client";

import type { AdminAd, AdResults, AdRules, AdStatus } from "@fd/api-client";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { useState } from "react";

import { Empty, ErrorNote, Pager, Pill, rupees, when } from "@/components/ui";
import { hasAny } from "@/lib/access";
import { useSession } from "@/lib/session";

const FILTERS: [AdStatus | "", string][] = [
  ["review", "To review"],
  ["running", "Running"],
  ["paused", "Paused by the restaurant"],
  ["rejected", "Not approved"],
  ["stopped", "Stopped by us"],
  ["ended", "Ended"],
  ["", "All"],
];
const LABEL: Record<AdStatus, string> = { review: "To review", running: "Running", paused: "Paused", rejected: "Not approved", stopped: "Stopped", ended: "Ended" };
const PAGE = 25;

/** Sponsored listings (#46): new ads to approve, what ads bring in, and the rules. */
export default function AdsPage() {
  const { api, tokens } = useSession();
  const canEdit = hasAny(tokens?.user.roles ?? [], "staff_marketing");
  const [status, setStatus] = useState<AdStatus | "">("review");
  const [page, setPage] = useState(1);
  const q = useQuery({
    queryKey: ["admin-ads", status, page],
    placeholderData: (prev) => prev,
    queryFn: async () => {
      const { data, error } = await api.catalog.GET("/v1/admin/ads", { params: { query: { ...(status ? { status } : {}), limit: PAGE, offset: (page - 1) * PAGE } } });
      if (error) throw new Error(error.error.message);
      return data;
    },
  });
  const d = q.data;

  return (
    <main>
      <h1>Ads</h1>
      <p className="muted">
        Restaurants pay for a place marked &quot;Ad&quot; on the home screen and in search. They pay per tap, out of their weekly payout, with 18% GST. A new ad shows only after
        someone here approves it.
      </p>
      {d && <Totals t={d.totals} />}
      <div className="row" role="group" aria-label="Which ads" style={{ flexWrap: "wrap", margin: "16px 0" }}>
        {FILTERS.map(([v, label]) => (
          <button
            key={v || "all"}
            className={`btn btn-small ${status === v ? "btn-primary" : ""}`}
            aria-pressed={status === v}
            onClick={() => {
              setStatus(v);
              setPage(1);
            }}
          >
            {label}
            {v === "review" && d?.waiting ? ` (${d.waiting})` : ""}
          </button>
        ))}
      </div>
      {q.isError && <ErrorNote error={q.error} />}
      {q.isPending && <p className="muted">Loading…</p>}
      {d && d.ads.length === 0 && <Empty>{status === "review" ? "Nothing to review." : "No ads here."}</Empty>}
      {d && d.ads.length > 0 && (
        <table className="grid">
          <thead>
            <tr>
              <th>Restaurant</th>
              <th>Ad</th>
              <th className="num">Shown</th>
              <th className="num">Paid taps</th>
              <th className="num">Spent</th>
              <th className="num">Orders</th>
              <th>Status</th>
              {canEdit && <th />}
            </tr>
          </thead>
          <tbody>
            {d.ads.map((a) => (
              <Row key={a.id} a={a} canEdit={canEdit} />
            ))}
          </tbody>
        </table>
      )}
      {d && (page > 1 || d.has_more) && <Pager page={page} pageCount={d.has_more ? page + 1 : page} setPage={setPage} busy={q.isFetching} />}
      <Rules canEdit={canEdit} />
    </main>
  );
}

const count = (n: number) => n.toLocaleString("en-IN");

function Totals({ t }: { t: AdResults }) {
  const cells: [string, string][] = [
    ["Shown", count(t.shown)],
    ["Paid taps", count(t.clicks)],
    ["Taps per 100 shown", t.shown ? ((t.clicks * 100) / t.shown).toFixed(1) : "–"],
    ["Earned before GST", rupees(t.spend_paise)],
    ["Per tap", t.clicks ? rupees(Math.round(t.spend_paise / t.clicks)) : "–"],
    ["Orders after a tap", count(t.orders)],
    ["Food sold in them", rupees(t.sales_paise)],
  ];
  return (
    <section className="panel" aria-label="Last 30 days">
      <h2 style={{ marginTop: 0 }}>Last 30 days</h2>
      <dl style={{ display: "grid", gridTemplateColumns: "repeat(auto-fit, minmax(130px, 1fr))", gap: 12, margin: 0 }}>
        {cells.map(([k, v]) => (
          <div key={k}>
            <dt className="muted">{k}</dt>
            <dd style={{ margin: 0, fontSize: 20, fontWeight: 600 }}>{v}</dd>
          </div>
        ))}
      </dl>
    </section>
  );
}

function Row({ a, canEdit }: { a: AdminAd; canEdit: boolean }) {
  const { api } = useSession();
  const qc = useQueryClient();
  const [why, setWhy] = useState<string | null>(null);
  const no = a.status === "review" ? "reject" : "stop";
  const decide = useMutation({
    mutationFn: async (v: { decision: "approve" | "reject" | "stop"; note?: string }) => {
      const { error } = await api.catalog.POST("/v1/admin/ads/{adID}/decision", { params: { path: { adID: a.id } }, body: v });
      if (error) throw new Error(error.error.message);
    },
    onSuccess: () => setWhy(null),
    onSettled: () => qc.invalidateQueries({ queryKey: ["admin-ads"] }),
  });
  const open = a.status === "review" || a.status === "running" || a.status === "paused";
  return (
    <tr>
      <td>
        <strong>{a.restaurant_name}</strong>
        <div className="muted">
          {a.area} · {a.rating > 0 ? `${a.rating.toFixed(1)} from ${count(a.rating_count)} ratings` : "no ratings yet"}
        </div>
      </td>
      <td>
        Up to {rupees(a.bid_paise)} a tap, {rupees(a.daily_budget_paise)} a day
        <div className="muted">
          {[a.in_home && "Home", a.in_search && "Search"].filter(Boolean).join(" and ")} · from {a.starts_on}
          {a.ends_on ? ` to ${a.ends_on}` : ""}
        </div>
        <div className="muted">Asked {when(a.created_at)}</div>
      </td>
      <td className="num">{count(a.results.shown)}</td>
      <td className="num">{count(a.results.clicks)}</td>
      <td className="num">{rupees(a.results.spend_paise)}</td>
      <td className="num">{count(a.results.orders)}</td>
      <td>
        <Pill value={{ review: "pending", running: "ok", paused: "pending", rejected: "bad", stopped: "bad", ended: "info" }[a.status]} label={LABEL[a.status]} />
        {a.note && <div className="muted">{a.note}</div>}
      </td>
      {canEdit && (
        <td>
          {decide.isError && <ErrorNote error={decide.error} />}
          {why !== null ? (
            <form
              onSubmit={(e) => {
                e.preventDefault();
                decide.mutate({ decision: no, note: why });
              }}
            >
              <div className="field">
                <label htmlFor={`why-${a.id}`}>Why? The owner reads this.</label>
                <input id={`why-${a.id}`} autoFocus required minLength={3} maxLength={200} value={why} onChange={(e) => setWhy(e.target.value)} />
              </div>
              <div className="row">
                <button className="btn btn-small btn-primary" disabled={decide.isPending}>
                  {no === "reject" ? "Don't approve" : "Stop the ad"}
                </button>
                <button type="button" className="btn btn-small" onClick={() => setWhy(null)}>
                  Cancel
                </button>
              </div>
            </form>
          ) : open ? (
            <div className="row">
              {a.status === "review" && (
                <button className="btn btn-small btn-primary" disabled={decide.isPending} onClick={() => decide.mutate({ decision: "approve" })}>
                  Approve
                </button>
              )}
              <button className="btn btn-small" disabled={decide.isPending} onClick={() => setWhy("")}>
                {no === "reject" ? "Don't approve…" : "Stop…"}
              </button>
            </div>
          ) : null}
        </td>
      )}
    </tr>
  );
}

type RuleField = Exclude<keyof AdRules, "enabled">;
const RULES: { key: RuleField; label: string; money: boolean; min: number; max: number }[] = [
  { key: "min_bid_paise", label: "Lowest price for a tap (₹)", money: true, min: 0.5, max: 500 },
  { key: "max_bid_paise", label: "Highest price for a tap (₹)", money: true, min: 0.5, max: 500 },
  { key: "min_budget_paise", label: "Smallest budget a day (₹)", money: true, min: 2.5, max: 100000 },
  { key: "max_budget_paise", label: "Largest budget a day (₹)", money: true, min: 2.5, max: 100000 },
  { key: "home_slots", label: "Ads on the home screen", money: false, min: 0, max: 4 },
  { key: "search_slots", label: "Ads in search", money: false, min: 0, max: 3 },
];

function Rules({ canEdit }: { canEdit: boolean }) {
  const { api } = useSession();
  const qc = useQueryClient();
  const key = ["ad-rules"];
  const q = useQuery({
    queryKey: key,
    queryFn: async () => {
      const { data, error } = await api.catalog.GET("/v1/admin/ads/rules");
      if (error) throw new Error(error.error.message);
      return data;
    },
  });
  const [form, setForm] = useState<{ enabled: boolean; n: Record<RuleField, string> } | null>(null); // null: as saved
  const save = useMutation({
    mutationFn: async (f: NonNullable<typeof form>) => {
      const n = Object.fromEntries(RULES.map((r) => [r.key, Math.round(Number(f.n[r.key]) * (r.money ? 100 : 1))])) as Record<RuleField, number>;
      const { data, error } = await api.catalog.PUT("/v1/admin/ads/rules", { body: { enabled: f.enabled, ...n } });
      if (error) throw new Error(error.error.message);
      return data;
    },
    onSuccess: (data) => {
      qc.setQueryData(key, data);
      setForm(null);
    },
  });
  if (!q.data) return q.isError ? <ErrorNote error={q.error} /> : null;
  const d = q.data;
  const f = form ?? { enabled: d.enabled, n: Object.fromEntries(RULES.map((r) => [r.key, String(r.money ? d[r.key] / 100 : d[r.key])])) as Record<RuleField, string> };
  return (
    <form
      className="panel"
      style={{ maxWidth: 680, marginTop: 24 }}
      onSubmit={(e) => {
        e.preventDefault();
        save.mutate(f);
      }}
    >
      <h2 style={{ marginTop: 0 }}>Rules</h2>
      <p className="muted">Prices are before GST. Running ads keep their amounts, but one that offers less than the lowest price stops showing until its owner raises it.</p>
      <label className="check" style={{ marginBottom: 14 }}>
        <input type="checkbox" disabled={!canEdit} checked={f.enabled} onChange={(e) => setForm({ ...f, enabled: e.target.checked })} />
        Show ads and take new ones
      </label>
      <div style={{ display: "grid", gridTemplateColumns: "repeat(auto-fit, minmax(200px, 1fr))", gap: "0 12px", alignItems: "end" }}>
        {RULES.map((r) => (
          <div className="field" key={r.key}>
            <label htmlFor={`rule-${r.key}`}>{r.label}</label>
            <input
              id={`rule-${r.key}`}
              type="number"
              required
              step={r.money ? "0.5" : "1"}
              min={r.min}
              max={r.max}
              disabled={!canEdit}
              value={f.n[r.key]}
              onChange={(e) => setForm({ ...f, n: { ...f.n, [r.key]: e.target.value } })}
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
