"use client";

import type { SalesDay } from "@fd/api-client";
import { useQuery } from "@tanstack/react-query";
import { useState } from "react";

import { useI18n } from "@/lib/i18n";
import { useRestaurant } from "@/lib/restaurant";
import { barHeights, hourLabel, isEmpty, peakHours, percent } from "@/lib/sales";
import { useSession } from "@/lib/session";

const RANGES = [7, 30] as const;

/** Sales dashboard (#29): what sold, when the rush is, and how fast the kitchen answers. Owners and managers. */
export default function SalesPage() {
  const { api } = useSession();
  const { t, money, locale } = useI18n();
  const restaurant = useRestaurant();
  const [days, setDays] = useState<(typeof RANGES)[number]>(7);
  const managed = restaurant.outlets.filter((o) => o.isManager);
  const [wantAll, setAll] = useState(false);
  const all = wantAll && managed.length > 1;

  const sales = useQuery({
    queryKey: ["sales", restaurant.id, days],
    queryFn: async () => {
      const { data, error } = await api.orders.GET("/v1/restaurants/{restaurantID}/sales", {
        params: { path: { restaurantID: restaurant.id }, query: { days } },
      });
      if (error || !data) throw new Error("sales");
      return data;
    },
    enabled: !all,
    staleTime: 60_000,
  });

  const s = sales.data;
  const hourBars = s ? barHeights(s.hours) : [];
  const peaks = s ? peakHours(s.hours) : [];

  return (
    <main className="page" style={{ maxWidth: 960 }}>
      <div style={{ display: "flex", flexWrap: "wrap", gap: 12, alignItems: "center", justifyContent: "space-between" }}>
        <h1 style={{ margin: 0 }}>{t("rest.sales.title")}</h1>
        {managed.length > 1 && (
          <div className="chips" role="group" aria-label={t("rest.outlet.title")} style={{ marginLeft: "auto" }}>
            {[false, true].map((v) => (
              <button key={String(v)} className="btn btn-small btn-chip" aria-pressed={all === v} onClick={() => setAll(v)}>
                {t(v ? "rest.sales.allOutlets" : "rest.sales.thisOutlet")}
              </button>
            ))}
          </div>
        )}
        <div className="chips" role="group" aria-label={t("rest.sales.range")}>
          {RANGES.map((r) => (
            <button key={r} className="btn btn-small btn-chip" aria-pressed={days === r} onClick={() => setDays(r)}>
              {t("rest.sales.lastDays", { count: r })}
            </button>
          ))}
        </div>
      </div>
      <p className="muted">{t("rest.sales.hint")}</p>
      {all && <AllOutlets days={days} />}
      {!all && sales.isError && <p className="error">{t("common.error")}</p>}
      {!all && sales.isPending && <p className="muted">{t("common.wait")}</p>}
      {!all && s && isEmpty(s) && <div className="empty">{t("rest.sales.empty")}</div>}
      {!all && s && !isEmpty(s) && (
        <>
          <section className="tiles" aria-label={t("rest.sales.summary")}>
            <Tile label={t("rest.sales.sales")} value={money(s.sales_paise)} />
            <Tile label={t("rest.sales.orders")} value={String(s.orders)} />
            <Tile label={t("rest.sales.avg")} value={money(s.avg_order_paise)} />
            <Tile label={t("rest.sales.rating")} value={s.rating_count > 0 ? `${s.rating.toFixed(1)} ★` : "–"} note={t("rest.sales.ratingCount", { count: s.rating_count })} />
            <Tile
              label={t("rest.sales.rejected")}
              value={`${percent(s.rejection_rate)}%`}
              note={t("rest.sales.rejectedNote", { count: s.rejected, missed: s.missed })}
              bad={s.rejection_rate > 0.05}
            />
            <Tile label={t("rest.sales.accept")} value={t("rest.sales.minutes", { minutes: s.accept_minutes })} />
            <Tile label={t("rest.sales.prep")} value={t("rest.sales.minutes", { minutes: s.prep_minutes })} />
          </section>

          <DayBars days={s.days} />

          <section className="card">
            <h2 style={{ marginTop: 0 }}>{t("rest.sales.byHour")}</h2>
            {peaks.length > 0 && <p style={{ marginTop: 0 }}>{t("rest.sales.rush", { hours: peaks.map((h) => hourLabel(locale, h)).join(", ") })}</p>}
            <div className="bars bars-hours" role="img" aria-label={t("rest.sales.byHour")}>
              {s.hours.map((n, h) => (
                <div className="bar" key={h} title={`${hourLabel(locale, h)}: ${t("rest.sales.ordersCount", { count: n })}`}>
                  <span className={peaks.includes(h) ? "fill peak" : "fill"} style={{ height: `${hourBars[h]}%` }} />
                  {h % 3 === 0 && <span className="label">{hourLabel(locale, h)}</span>}
                </div>
              ))}
            </div>
          </section>

          <section className="card">
            <h2 style={{ marginTop: 0 }}>{t("rest.sales.top")}</h2>
            {s.top_dishes.length === 0 ? (
              <p className="muted">{t("rest.sales.empty")}</p>
            ) : (
              <table className="table">
                <thead>
                  <tr>
                    <th>{t("rest.sales.dish")}</th>
                    <th style={{ textAlign: "right" }}>{t("rest.sales.sold")}</th>
                    <th style={{ textAlign: "right" }}>{t("rest.sales.sales")}</th>
                  </tr>
                </thead>
                <tbody>
                  {s.top_dishes.map((d) => (
                    <tr key={d.item_id}>
                      <td>{d.name}</td>
                      <td style={{ textAlign: "right" }}>{d.quantity}</td>
                      <td style={{ textAlign: "right" }}>{money(d.sales_paise)}</td>
                    </tr>
                  ))}
                </tbody>
              </table>
            )}
          </section>
        </>
      )}
    </main>
  );
}

function DayBars({ days }: { days: SalesDay[] }) {
  const { t, money, locale } = useI18n();
  const heights = barHeights(days.map((d) => d.sales_paise));
  const week = days.length <= 7;
  const day = (d: string, opts: Intl.DateTimeFormatOptions) => new Intl.DateTimeFormat(`${locale}-IN`, opts).format(new Date(`${d}T12:00:00+05:30`));
  return (
    <section className="card">
      <h2 style={{ marginTop: 0 }}>{t("rest.sales.byDay")}</h2>
      <div className="bars" role="img" aria-label={t("rest.sales.byDay")}>
        {days.map((d, i) => (
          <div className="bar" key={d.day} title={`${day(d.day, { day: "numeric", month: "short" })}: ${money(d.sales_paise)} · ${t("rest.sales.ordersCount", { count: d.delivered })}`}>
            <span className="fill" style={{ height: `${heights[i]}%` }} />
            {(week || i % 5 === 0 || i === days.length - 1) && (
              <span className="label">{day(d.day, week ? { weekday: "short" } : { day: "numeric", month: "short" })}</span>
            )}
          </div>
        ))}
      </div>
    </section>
  );
}

/** Every outlet added up, best seller first (#44). */
function AllOutlets({ days }: { days: number }) {
  const { api, tokens } = useSession();
  const { t, money } = useI18n();
  const { outlets } = useRestaurant();
  const q = useQuery({
    queryKey: ["sales", "all", tokens?.user.id, days],
    queryFn: async () => {
      const { data, error } = await api.orders.GET("/v1/sales", { params: { query: { days } } });
      if (error || !data) throw new Error("sales");
      return data;
    },
    staleTime: 60_000,
  });
  if (q.isError) return <p className="error">{t("common.error")}</p>;
  if (!q.data) return <p className="muted">{t("common.wait")}</p>;
  const s = q.data;
  return (
    <>
      <section className="tiles" aria-label={t("rest.sales.summary")}>
        <Tile label={t("rest.sales.sales")} value={money(s.sales_paise)} />
        <Tile label={t("rest.sales.orders")} value={String(s.orders)} />
        <Tile label={t("rest.sales.avg")} value={money(s.avg_order_paise)} />
      </section>
      <DayBars days={s.days} />
      <section className="card">
        <h2 style={{ marginTop: 0 }}>{t("rest.sales.byOutlet")}</h2>
        <table className="table">
          <thead>
            <tr>
              <th>{t("rest.sales.outlet")}</th>
              <th style={{ textAlign: "right" }}>{t("rest.sales.orders")}</th>
              <th style={{ textAlign: "right" }}>{t("rest.sales.rejectedShort")}</th>
              <th style={{ textAlign: "right" }}>{t("rest.sales.sales")}</th>
            </tr>
          </thead>
          <tbody>
            {s.outlets.map((o) => (
              <tr key={o.restaurant_id}>
                <td>{outlets.find((x) => x.id === o.restaurant_id)?.name || "…"}</td>
                <td style={{ textAlign: "right" }}>{o.orders}</td>
                <td style={{ textAlign: "right" }}>{o.rejected}</td>
                <td style={{ textAlign: "right" }}>{money(o.sales_paise)}</td>
              </tr>
            ))}
          </tbody>
        </table>
      </section>
    </>
  );
}

function Tile({ label, value, note, bad }: { label: string; value: string; note?: string; bad?: boolean }) {
  return (
    <div className={bad ? "tile tile-bad" : "tile"}>
      <span className="tile-label">{label}</span>
      <span className="tile-value">{value}</span>
      {note && <span className="tile-note">{note}</span>}
    </div>
  );
}
