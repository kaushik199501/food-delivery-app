"use client";

import type { Cohort } from "@fd/api-client";
import { keepPreviousData, useQuery } from "@tanstack/react-query";
import { useState } from "react";

import { Empty, ErrorNote, rupees } from "@/components/ui";
import {
  addDays,
  analyticsCsv,
  average,
  before,
  byDay,
  byZone,
  change,
  cohortCsv,
  cohortRows,
  daysBetween,
  heatStep,
  inZone,
  lost,
  minutes,
  onTime,
  rangeProblem,
  topReasons,
  total,
  type Totals,
  type ZoneFilter,
} from "@/lib/analytics";
import { saveFile } from "@/lib/download";
import { kolkataToday } from "@/lib/riders";
import { useSession } from "@/lib/session";

const RANGES = [7, 30, 90] as const;
const count = (n: number | null) => (n === null ? "–" : Math.round(n).toLocaleString("en-IN"));
const money = (p: number | null) => (p === null ? "–" : rupees(Math.round(p / 100) * 100));
const mins = (n: number | null) => (n === null ? "–" : `${Math.round(n)} min`);
const percent = (n: number | null) => (n === null ? "–" : `${Math.round(n * 100)}%`);
const dayText = (day: string, long = false) =>
  new Intl.DateTimeFormat("en-IN", { timeZone: "UTC", day: "numeric", month: "short", ...(long && { weekday: "short" }) }).format(new Date(`${day}T00:00:00Z`));

/** How the business does by day and zone, and whether customers come back (#54). */
export default function AnalyticsPage() {
  const { api } = useSession();
  const today = kolkataToday();
  const [range, setRange] = useState({ from: addDays(today, -29), to: today });
  const [zone, setZone] = useState<ZoneFilter>("");
  const problem = rangeProblem(range.from, range.to, today);
  const days = problem ? 0 : daysBetween(range.from, range.to);
  const prior = problem ? range : before(range.from, range.to);

  const load = (r: { from: string; to: string }) => ({
    queryKey: ["analytics", r.from, r.to],
    queryFn: async () => {
      const { data, error } = await api.orders.GET("/v1/admin/analytics", { params: { query: r } });
      if (!data) throw new Error((error as { error?: { message?: string } } | undefined)?.error?.message ?? "Could not load the figures");
      return data;
    },
    enabled: !problem,
    staleTime: 60_000,
    placeholderData: keepPreviousData,
  });
  const now = useQuery(load(range));
  const then = useQuery(load(prior));
  const zones = useQuery({
    queryKey: ["zone-names"],
    queryFn: async () => (await api.catalog.GET("/v1/zones")).data?.zones ?? [],
    staleTime: 5 * 60_000,
  });
  const zoneName = (id?: string) => (id ? (zones.data?.find((z) => z.id === id)?.name ?? "Closed zone") : "Zone not recorded");

  const d = now.data;
  const rows = d ? inZone(d.rows, zone) : [];
  const t = total(rows);
  const p = then.data && !then.isPlaceholderData ? total(inZone(then.data.rows, zone)) : null;
  // The dates of the figures on screen, which trail the form while new ones load.
  const series = d ? byDay(rows, d.from, d.to) : [];

  return (
    <main>
      <h1>Analytics</h1>
      <div className="filters">
        <div className="chips" role="group" aria-label="Period" style={{ marginBottom: 0 }}>
          {RANGES.map((n) => {
            const from = addDays(today, 1 - n);
            return (
              <button key={n} className="btn btn-chip" aria-pressed={range.from === from && range.to === today} onClick={() => setRange({ from, to: today })}>
                Last {n} days
              </button>
            );
          })}
        </div>
        <input type="date" aria-label="From" value={range.from} max={today} onChange={(e) => setRange({ ...range, from: e.target.value })} />
        <input type="date" aria-label="To" value={range.to} max={today} onChange={(e) => setRange({ ...range, to: e.target.value })} />
        <select aria-label="Zone" value={zone} onChange={(e) => setZone(e.target.value)}>
          <option value="">All zones</option>
          {zones.data?.map((z) => (
            <option key={z.id} value={z.id}>
              {z.name}
            </option>
          ))}
          <option value="none">Zone not recorded</option>
        </select>
        <button className="btn" disabled={!rows.length} onClick={() => d && saveFile(analyticsCsv(rows, zoneName), `orders-by-day-and-zone-${d.from}-to-${d.to}.csv`)}>
          Download CSV
        </button>
      </div>
      {problem && <p className="error">{problem}</p>}
      <ErrorNote error={now.error ?? then.error} />
      {now.isPending && !problem && <p className="muted">Loading…</p>}
      {d && t.orders === 0 && <Empty>No orders in this period{zone ? " and zone" : ""}.</Empty>}
      {d && t.orders > 0 && (
        <div style={{ opacity: now.isPlaceholderData ? 0.5 : 1 }}>
          <div className="an-charts">
            <Chart label="Orders" value={count(t.orders)} note={change(t.orders, p?.orders ?? null, days, "percent")} series={series} of={(x) => x.orders} show={count} />
            <Chart
              label="Sales"
              value={money(t.sales_paise)}
              note={change(t.sales_paise, p?.sales_paise ?? null, days, "percent")}
              series={series}
              of={(x) => x.sales_paise}
              show={money}
            />
            <Chart label="Order to door, average" value={mins(minutes(t))} note={change(minutes(t), p && minutes(p), days, "minutes")} series={series} of={minutes} show={mins} />
            <Chart label="Cancelled or rejected" value={percent(lost(t))} note={change(lost(t), p && lost(p), days, "points")} series={series} of={lost} show={percent} />
          </div>
          <p className="muted">
            Sales are the food in delivered orders after the restaurants&apos; own discounts, before fees and tax. Days are Kolkata days
            {d.to === today && "; today is still running"}. Checkouts nobody paid for are left out.
          </p>

          <section className="panel">
            <h2>By zone</h2>
            <Figures head="Zone" rows={byZone(rows).map((z) => ({ key: z.zone ?? "none", name: zoneName(z.zone), t: z.t }))} all={t} />
          </section>
          <Reasons rows={topReasons(inZone(d.reasons, zone))} all={t.cancelled + t.rejected} />
          <details className="panel">
            <summary>
              <strong>Every day</strong>
            </summary>
            <Figures head="Day" rows={[...series].reverse().map((s) => ({ key: s.day, name: dayText(s.day, true), t: s.t }))} />
          </details>
        </div>
      )}
      <Returning zone={zone === "none" ? "" : zone} zoneText={zone && zone !== "none" ? zoneName(zone) : ""} />
    </main>
  );
}

/** One measure: the figure for the whole period, and a bar for each day under it. */
function Chart(props: {
  label: string;
  value: string;
  note: string | null;
  series: { day: string; t: Totals }[];
  of: (t: Totals) => number | null;
  show: (n: number | null) => string;
}) {
  const { label, value, note, series, of, show } = props;
  const [at, setAt] = useState<number | null>(null);
  const values = series.map((s) => of(s.t));
  const top = Math.max(...values.map((v) => v ?? 0));
  const day = at === null ? undefined : series[at];
  return (
    <section className="panel an-chart">
      <h2>{label}</h2>
      <p className="an-value">{value}</p>
      <p className="muted an-note">{note ?? "Nothing to compare with yet"}</p>
      <div className="an-plot" role="img" aria-label={`${label} by day. Highest ${show(top)}. The figures are in the table Every day.`} onMouseLeave={() => setAt(null)}>
        {values.map((v, i) => (
          <span key={series[i]!.day} className={`an-slot${at === i ? " on" : ""}`} onMouseEnter={() => setAt(i)} onClick={() => setAt(i)}>
            {!!v && <span style={{ height: `${(v / top) * 100}%` }} />}
          </span>
        ))}
      </div>
      {/* The line under the bars doubles as the tooltip, so it never covers them. */}
      <p className="an-axis muted">
        {day ? (
          <span>
            {dayText(day.day, true)}: <strong>{show(of(day.t))}</strong>
          </span>
        ) : (
          <>
            <span>{series[0] && dayText(series[0].day)}</span>
            <span>Highest {show(top)}</span>
            <span>{series.length > 1 && dayText(series.at(-1)!.day)}</span>
          </>
        )}
      </p>
    </section>
  );
}

function Figures({ head, rows, all }: { head: string; rows: { key: string; name: string; t: Totals }[]; all?: Totals }) {
  const cells = (t: Totals) => (
    <>
      <td className="num">{count(t.orders)}</td>
      <td className="num">{count(t.delivered)}</td>
      <td className="num">{money(t.sales_paise)}</td>
      <td className="num">{money(average(t))}</td>
      <td className="num">{mins(minutes(t))}</td>
      <td className="num">{percent(onTime(t))}</td>
      <td className="num">{count(t.cancelled)}</td>
      <td className="num">{count(t.rejected)}</td>
    </>
  );
  return (
    <div className="an-scroll">
      <table className="grid compact">
        <thead>
          <tr>
            <th>{head}</th>
            {["Orders", "Delivered", "Sales", "Average order", "Order to door", "On time", "Cancelled", "Rejected"].map((h) => (
              <th key={h} className="num">
                {h}
              </th>
            ))}
          </tr>
        </thead>
        <tbody>
          {rows.map((r) => (
            <tr key={r.key}>
              <td>{r.name}</td>
              {cells(r.t)}
            </tr>
          ))}
          {all && rows.length > 1 && (
            <tr className="an-all">
              <td>All</td>
              {cells(all)}
            </tr>
          )}
        </tbody>
      </table>
    </div>
  );
}

function Reasons({ rows, all }: { rows: ReturnType<typeof topReasons>; all: number }) {
  if (!rows.length) return null;
  return (
    <section className="panel">
      <h2>Why orders were cancelled or rejected</h2>
      <table className="grid compact">
        <thead>
          <tr>
            <th>Reason</th>
            <th>What happened</th>
            <th className="num">Orders</th>
            <th className="num">Share</th>
          </tr>
        </thead>
        <tbody>
          {rows.map((r) => (
            <tr key={`${r.status} ${r.label}`}>
              <td>{r.label}</td>
              <td>{r.status === "cancelled" ? "Cancelled" : "Rejected by the restaurant"}</td>
              <td className="num">{count(r.orders)}</td>
              <td className="num">{percent(r.orders / all)}</td>
            </tr>
          ))}
        </tbody>
      </table>
    </section>
  );
}

/** Of the customers who first ordered in a week or month, how many came back later. */
function Returning({ zone, zoneText }: { zone: string; zoneText: string }) {
  const { api } = useSession();
  const [by, setBy] = useState<"week" | "month">("week");
  const q = useQuery({
    queryKey: ["cohorts", by, zone],
    queryFn: async (): Promise<Cohort[]> => {
      const { data } = await api.orders.GET("/v1/admin/analytics/cohorts", { params: { query: { by, ...(zone && { zone_id: zone }) } } });
      if (!data) throw new Error("Could not load returning customers");
      return data.cohorts;
    },
    staleTime: 10 * 60_000,
  });
  const rows = cohortRows(q.data ?? []);
  const most = Math.max(0, ...rows.map((r) => r.back.length));
  const title = (start: string) =>
    by === "week" ? dayText(start) : new Intl.DateTimeFormat("en-IN", { timeZone: "UTC", month: "long", year: "numeric" }).format(new Date(`${start}T00:00:00Z`));
  return (
    <section className="panel">
      <h2>Customers who came back</h2>
      <p className="muted">
        Each line is the customers whose first delivered order{zoneText && ` (in ${zoneText})`} was in that {by}, and the share of them that ordered again in each {by} after it.
        The last figure on a line is for the current {by}, which is still running. The dates chosen above don&apos;t change this table.
      </p>
      <div className="filters">
        <div className="chips" role="group" aria-label="Group by" style={{ marginBottom: 0 }}>
          {(["week", "month"] as const).map((b) => (
            <button key={b} className="btn btn-small btn-chip" aria-pressed={by === b} onClick={() => setBy(b)}>
              By {b}
            </button>
          ))}
        </div>
        <button className="btn btn-small" disabled={!q.data} onClick={() => q.data && saveFile(cohortCsv(q.data, by), `returning-customers-by-${by}.csv`)}>
          Download CSV
        </button>
      </div>
      <ErrorNote error={q.error} />
      {q.isPending && <p className="muted">Loading…</p>}
      {q.data && rows.length === 0 && <Empty>No first orders in the last {by === "week" ? "8 weeks" : "6 months"}.</Empty>}
      {rows.length > 0 && (
        <div className="an-scroll">
          <table className="heat">
            <thead>
              <tr>
                <th>{by === "week" ? "Week from" : "Month"}</th>
                <th className="num">New customers</th>
                {Array.from({ length: most }, (_, i) => (
                  <th key={i} className="num">
                    {i + 1} {by}
                    {i ? "s" : ""} later
                  </th>
                ))}
              </tr>
            </thead>
            <tbody>
              {rows.map((r) => (
                <tr key={r.start}>
                  <th scope="row">{title(r.start)}</th>
                  <td className="num">{count(r.size)}</td>
                  {r.back.map((s, i) => (
                    <td key={i} className={r.size ? `num heat-${heatStep(s)}` : "num"} title={`${Math.round(s * r.size)} of ${r.size} customers`}>
                      {r.size ? percent(s) : "–"}
                    </td>
                  ))}
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      )}
    </section>
  );
}
