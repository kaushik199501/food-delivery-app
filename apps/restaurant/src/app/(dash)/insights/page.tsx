"use client";

import type { Benchmark, BenchmarkMetric, DishSales, Insights } from "@fd/api-client";
import type { MessageKey } from "@fd/i18n";
import { useQuery } from "@tanstack/react-query";
import Link from "next/link";
import { useState } from "react";

import { useI18n } from "@/lib/i18n";
import { busiest, funnel, heat, hourSpan, leastSold, share, weakStep, type Funnel } from "@/lib/insights";
import { useRestaurant } from "@/lib/restaurant";
import { fetchRestaurantPage } from "@/lib/restaurantPage";
import { hourLabel } from "@/lib/sales";
import { useSession } from "@/lib/session";

const RANGES = [30, 90] as const;

/** Business insights (#47): what turns visitors into orders, and how that compares nearby. */
export default function InsightsPage() {
  const { api } = useSession();
  const { t } = useI18n();
  const { id } = useRestaurant();
  const [days, setDays] = useState<(typeof RANGES)[number]>(30);
  const insights = useQuery({
    queryKey: ["insights", id, days],
    queryFn: async () => {
      const { data } = await api.orders.GET("/v1/restaurants/{restaurantID}/insights", { params: { path: { restaurantID: id }, query: { days } } });
      if (!data) throw new Error("insights");
      return data;
    },
    staleTime: 5 * 60_000,
  });
  const visits = useQuery({
    queryKey: ["visits", id, days],
    queryFn: async () => {
      const { data } = await api.catalog.GET("/v1/restaurants/{id}/visits", { params: { path: { id }, query: { days } } });
      if (!data) throw new Error("visits");
      return data.days;
    },
    staleTime: 5 * 60_000,
  });
  // The top bar already has the menu in the cache.
  const page = useQuery({ queryKey: ["restaurant", id], queryFn: () => fetchRestaurantPage(api, id) });
  const s = insights.data;

  return (
    <main className="page" style={{ maxWidth: 960 }}>
      <div style={{ display: "flex", flexWrap: "wrap", gap: 12, alignItems: "center", justifyContent: "space-between" }}>
        <h1 style={{ margin: 0 }}>{t("rest.ins.title")}</h1>
        <div className="chips" role="group" aria-label={t("rest.sales.range")}>
          {RANGES.map((r) => (
            <button key={r} className="btn btn-small btn-chip" aria-pressed={days === r} onClick={() => setDays(r)}>
              {t("rest.sales.lastDays", { count: r })}
            </button>
          ))}
        </div>
      </div>
      <p className="muted">{t("rest.ins.hint")}</p>
      {insights.isError && <p className="error">{t("common.error")}</p>}
      {insights.isPending && <p className="muted">{t("common.wait")}</p>}
      {s && (
        <>
          {visits.data && <Steps f={funnel(visits.data, s.buyers)} from={s.from} />}
          {visits.isError && <p className="error">{t("common.error")}</p>}
          {s.customers.total === 0 ? (
            <div className="empty">{t("rest.sales.empty")}</div>
          ) : (
            <>
              <Customers c={s.customers} />
              <Week week={s.week} />
              <div className="ins-pair">
                <Dishes title={t("rest.sales.top")} rows={s.dishes.slice(0, 5)} />
                {page.data && <Slow rows={leastSold(page.data.menu, s.dishes)} />}
              </div>
            </>
          )}
          <Nearby b={s.benchmark} />
        </>
      )}
    </main>
  );
}

function Steps({ f, from }: { f: Funnel; from: string }) {
  const { t, locale } = useI18n();
  const count = new Intl.NumberFormat(`${locale}-IN`);
  const steps: [MessageKey, number][] = [
    ["rest.ins.menu", f.menu],
    ["rest.ins.cart", f.cart],
    ["rest.ins.ordered", f.ordered],
  ];
  const weak = weakStep(f);
  const since = f.since && f.since > from ? new Intl.DateTimeFormat(`${locale}-IN`, { day: "numeric", month: "long" }).format(new Date(`${f.since}T12:00:00+05:30`)) : null;
  return (
    <section className="card">
      <h2 style={{ marginTop: 0 }}>{t("rest.ins.funnel")}</h2>
      {f.menu === 0 ? (
        <p className="muted">{t("rest.ins.noVisits")}</p>
      ) : (
        <>
          <ol className="funnel">
            {steps.map(([label, n], i) => (
              <li key={label}>
                <span>
                  {t(label)} <strong>{count.format(n)}</strong>
                  {i > 0 && <span className="muted"> {t("rest.ins.ofMenu", { percent: share(n, f.menu) })}</span>}
                </span>
                <span className="funnel-bar" style={{ width: `${Math.max(share(n, f.menu), 1)}%` }} />
              </li>
            ))}
          </ol>
          {weak && <p style={{ marginBottom: 8 }}>{t(weak === "menu" ? "rest.ins.tipMenu" : "rest.ins.tipCart")}</p>}
          <p className="muted" style={{ margin: 0, fontSize: 14 }}>
            {t("rest.ins.once")} {since && t("rest.ins.since", { date: since })}
          </p>
        </>
      )}
    </section>
  );
}

function Customers({ c }: { c: Insights["customers"] }) {
  const { t, locale } = useI18n();
  const count = new Intl.NumberFormat(`${locale}-IN`);
  const part = new Intl.NumberFormat(`${locale}-IN`, { style: "percent" });
  const tiles: [MessageKey, number, MessageKey | null][] = [
    ["rest.ins.total", c.total, null],
    ["rest.ins.new", c.new, "rest.ins.newNote"],
    ["rest.ins.returning", c.returning, "rest.ins.returningNote"],
    ["rest.ins.again", c.ordered_again, "rest.ins.againNote"],
  ];
  return (
    <section aria-label={t("rest.ins.customers")}>
      <h2>{t("rest.ins.customers")}</h2>
      <div className="tiles">
        {tiles.map(([label, n, note], i) => (
          <div className="tile" key={label}>
            <span className="tile-label">{t(label)}</span>
            <span className="tile-value">{i === 0 ? count.format(n) : `${count.format(n)} (${part.format(share(n, c.total) / 100)})`}</span>
            {note && <span className="tile-note">{t(note)}</span>}
          </div>
        ))}
      </div>
    </section>
  );
}

/** A real table, so the numbers are there for a screen reader and when printed. */
function Week({ week }: { week: number[][] }) {
  const { t, locale } = useI18n();
  const span = hourSpan(week);
  if (!span) return null;
  const hours = Array.from({ length: span[1] - span[0] + 1 }, (_, i) => span[0] + i);
  const max = Math.max(...week.flat());
  const day = (d: number, weekday: "short" | "long") =>
    new Intl.DateTimeFormat(`${locale}-IN`, { weekday, timeZone: "Asia/Kolkata" }).format(new Date(Date.UTC(2026, 0, 5 + d))); // a Monday
  return (
    <section className="card">
      <h2 style={{ marginTop: 0 }}>{t("rest.ins.week")}</h2>
      <p style={{ margin: "0 0 4px" }}>
        {t("rest.ins.busiest", {
          times: busiest(week)
            .map((b) => `${day(b.day, "long")} ${hourLabel(locale, b.hour)}`)
            .join(", "),
        })}
      </p>
      <p className="muted" style={{ marginTop: 0, fontSize: 14 }}>
        {t("rest.ins.weekHint")}
      </p>
      <table className="heat">
        <thead>
          <tr>
            <th scope="col">
              <span className="sr-only">{t("rest.ins.day")}</span>
            </th>
            {hours.map((h, i) => (
              <th key={h} scope="col" aria-label={hourLabel(locale, h)}>
                {i % 3 === 0 && <span className="heat-hour">{hourLabel(locale, h)}</span>}
              </th>
            ))}
          </tr>
        </thead>
        <tbody>
          {week.map((row, d) => (
            <tr key={d}>
              <th scope="row">{day(d, "short")}</th>
              {hours.map((h) => (
                <td key={h} className={`heat-${heat(row[h]!, max)}`} title={`${day(d, "long")} ${hourLabel(locale, h)}: ${t("rest.sales.ordersCount", { count: row[h]! })}`}>
                  <span>{row[h] || ""}</span>
                </td>
              ))}
            </tr>
          ))}
        </tbody>
      </table>
    </section>
  );
}

function Dishes({ title, rows }: { title: string; rows: Pick<DishSales, "name" | "quantity">[] }) {
  const { t } = useI18n();
  return (
    <section className="card">
      <h2 style={{ marginTop: 0 }}>{title}</h2>
      <DishTable rows={rows} sold={t("rest.sales.sold")} dish={t("rest.sales.dish")} />
    </section>
  );
}

function DishTable({ rows, sold, dish }: { rows: Pick<DishSales, "name" | "quantity">[]; sold: string; dish: string }) {
  return (
    <table className="table">
      <thead>
        <tr>
          <th>{dish}</th>
          <th style={{ textAlign: "right" }}>{sold}</th>
        </tr>
      </thead>
      <tbody>
        {rows.map((d) => (
          <tr key={d.name}>
            <td>{d.name}</td>
            <td style={{ textAlign: "right" }}>{d.quantity}</td>
          </tr>
        ))}
      </tbody>
    </table>
  );
}

function Slow({ rows }: { rows: { name: string; quantity: number }[] }) {
  const { t } = useI18n();
  if (!rows.length) return null;
  return (
    <section className="card">
      <h2 style={{ marginTop: 0 }}>{t("rest.ins.least")}</h2>
      <DishTable rows={rows} sold={t("rest.sales.sold")} dish={t("rest.sales.dish")} />
      <p className="muted" style={{ fontSize: 14 }}>
        {t("rest.ins.leastHint")}
      </p>
      <Link href="/menu" className="btn btn-small">
        {t("rest.ins.openMenu")}
      </Link>
    </section>
  );
}

const METRIC: Record<BenchmarkMetric["key"], MessageKey> = {
  orders_a_day: "rest.ins.k.orders_a_day",
  average_order: "rest.sales.avg",
  orders_a_customer: "rest.ins.k.orders_a_customer",
  prep_minutes: "rest.sales.prep",
  rejected: "rest.sales.rejected",
  rating: "rest.sales.rating",
};
const STANDING: Record<BenchmarkMetric["standing"], [MessageKey, string]> = {
  better: ["rest.ins.better", "▲"],
  same: ["rest.ins.same", "＝"],
  behind: ["rest.ins.behind", "▼"],
};

function Nearby({ b }: { b: Benchmark | null }) {
  const { t, money, locale } = useI18n();
  const num = (v: number, o: Intl.NumberFormatOptions) => new Intl.NumberFormat(`${locale}-IN`, o).format(v);
  const show = (key: BenchmarkMetric["key"], v: number) => {
    if (key === "average_order") return money(v);
    if (key === "prep_minutes") return t("rest.sales.minutes", { minutes: v });
    if (key === "rejected") return num(v, { style: "percent" });
    return num(v, { minimumFractionDigits: 1, maximumFractionDigits: 1 });
  };
  return (
    <section className="card">
      <h2 style={{ marginTop: 0 }}>{t("rest.ins.nearby")}</h2>
      {!b ? (
        <p className="muted">{t("rest.ins.nearbyNone")}</p>
      ) : (
        <>
          <p className="muted" style={{ marginTop: 0 }}>
            {t(b.alike ? "rest.ins.nearbyAlike" : "rest.ins.nearbyAny", { count: b.outlets, km: b.km })}
          </p>
          <table className="table">
            <thead>
              <tr>
                <th>{t("rest.ins.metric")}</th>
                <th style={{ textAlign: "right" }}>{t("rest.ins.you")}</th>
                <th style={{ textAlign: "right" }}>{t("rest.ins.typical")}</th>
                <th>
                  <span className="sr-only">{t("rest.ins.nearby")}</span>
                </th>
              </tr>
            </thead>
            <tbody>
              {b.rows.map((r) => (
                <tr key={r.key}>
                  <td>{t(METRIC[r.key])}</td>
                  <td style={{ textAlign: "right", fontWeight: 700 }}>{show(r.key, r.yours)}</td>
                  <td style={{ textAlign: "right" }}>{show(r.key, r.typical)}</td>
                  <td className="standing">
                    <span className={`standing-${r.standing}`} aria-hidden>
                      {STANDING[r.standing][1]}
                    </span>{" "}
                    {t(STANDING[r.standing][0])}
                  </td>
                </tr>
              ))}
            </tbody>
          </table>
        </>
      )}
    </section>
  );
}
