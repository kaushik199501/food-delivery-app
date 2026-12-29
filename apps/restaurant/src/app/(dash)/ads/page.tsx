"use client";

import type { AdCampaign, AdRules, RestaurantAds } from "@fd/api-client";
import type { MessageKey } from "@fd/i18n";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { useState, type FormEvent, type ReactNode } from "react";

import { adStatus, checkAd, covers, fromAd, newAd, toAdInput, totals, type AdField, type AdForm, type AdProblems, type AdShownStatus } from "@/lib/ads";
import { useI18n } from "@/lib/i18n";
import { useRestaurant } from "@/lib/restaurant";
import { useSession } from "@/lib/session";

const TONE: Record<AdShownStatus, string> = {
  review: "pill",
  running: "pill pill-ok",
  scheduled: "pill",
  paused: "pill pill-warn",
  rejected: "pill pill-bad",
  stopped: "pill pill-bad",
  ended: "pill",
};

/** The outlet's sponsored listing (#46): what a tap may cost, the day's budget, and what it brought in. Owners only. */
export default function AdsPage() {
  const { api } = useSession();
  const { t } = useI18n();
  const { id } = useRestaurant();
  const [now] = useState(() => new Date());
  const [open, setOpen] = useState(false);
  const q = useQuery({
    queryKey: ["ads", id],
    queryFn: async () => {
      const { data, error } = await api.catalog.GET("/v1/restaurants/{id}/ads", { params: { path: { id } } });
      if (error) throw new Error(error.error.message);
      return data;
    },
  });
  const d = q.data;

  return (
    <main className="page">
      <h1 style={{ marginTop: 0 }}>{t("rest.tab.ads")}</h1>
      <p className="muted">{t("rest.ad.hint")}</p>
      {q.isPending && <p className="muted">{t("common.wait")}</p>}
      {q.isError && <p className="error">{t("common.error")}</p>}
      {d && !d.rules.enabled && <p className="note">{t("rest.ad.off")}</p>}
      {d?.current && <Current key={d.current.id} ad={d.current} rules={d.rules} now={now} />}
      {d && !d.current && d.past[0]?.note && <PastAd a={d.past[0]} now={now} />}
      {d?.rules.enabled && !d.current && !open && (
        <button className="btn btn-primary" style={{ marginBottom: 16 }} onClick={() => setOpen(true)}>
          {t("rest.ad.new")}
        </button>
      )}
      {d && !d.current && open && <AdEditor key={id} rules={d.rules} now={now} onDone={() => setOpen(false)} />}
      {d && d.days.length > 0 && <Results days={d.days} />}
      {d && d.past.length > 0 && (
        <details>
          <summary>{t("rest.ad.past")}</summary>
          {d.past.map((a) => (
            <PastAd key={a.id} a={a} now={now} />
          ))}
        </details>
      )}
    </main>
  );
}

function useDay() {
  const { locale } = useI18n();
  return (day: string) => new Intl.DateTimeFormat(`${locale}-IN`, { day: "numeric", month: "short", timeZone: "UTC" }).format(new Date(`${day}T00:00:00Z`));
}

function Facts({ a }: { a: AdCampaign }) {
  const { t, money } = useI18n();
  const day = useDay();
  return (
    <div className="meta">
      <span>{t("rest.ad.perTap", { amount: money(a.bid_paise) })}</span>
      <span>{t("rest.ad.perDay", { amount: money(a.daily_budget_paise) })}</span>
      {a.in_home && <span>{t("rest.ad.home")}</span>}
      {a.in_search && <span>{t("rest.ad.inSearch")}</span>}
      {a.ends_on && <span>{t("rest.ad.until", { date: day(a.ends_on) })}</span>}
    </div>
  );
}

function PastAd({ a, now }: { a: AdCampaign; now: Date }) {
  const { t } = useI18n();
  const day = useDay();
  const s = adStatus(a, now);
  return (
    <section className="card">
      <div className="card-head">
        <strong>{day(a.starts_on)}</strong>
        <span className={TONE[s]}>{t(`rest.ad.status.${s}` as MessageKey)}</span>
      </div>
      <Facts a={a} />
      {a.note && <p className="note">{a.note}</p>}
    </section>
  );
}

function Current({ ad, rules, now }: { ad: AdCampaign; rules: AdRules; now: Date }) {
  const { api } = useSession();
  const { t } = useI18n();
  const { id } = useRestaurant();
  const qc = useQueryClient();
  const key = ["ads", id];
  const day = useDay();
  const [mode, setMode] = useState<"view" | "edit" | "end">("view");
  const status = adStatus(ad, now);

  // Optimistic: the pill changes at once and changes back if saving fails.
  const move = useMutation({
    mutationFn: async (to: "running" | "paused" | "ended") => {
      const { error } = await api.catalog.PUT("/v1/restaurants/{id}/ads/{adID}", {
        params: { path: { id, adID: ad.id } },
        body: { status: to, ...toAdInput(fromAd(ad)) },
      });
      if (error) throw new Error(error.error.message);
    },
    onMutate: async (to) => {
      await qc.cancelQueries({ queryKey: key });
      const before = qc.getQueryData<RestaurantAds>(key);
      if (to !== "ended") qc.setQueryData<RestaurantAds>(key, (o) => o && { ...o, current: o.current && { ...o.current, status: to } });
      return { before };
    },
    onError: (_e, _v, c) => qc.setQueryData(key, c?.before),
    onSettled: () => qc.invalidateQueries({ queryKey: key }),
  });

  if (mode === "edit") return <AdEditor ad={ad} rules={rules} now={now} onDone={() => setMode("view")} />;
  return (
    <section className="card">
      <div className="card-head">
        <strong style={{ fontSize: 17 }}>{t("rest.ad.yours")}</strong>
        <span className={TONE[status]}>{t(`rest.ad.status.${status}` as MessageKey, { date: day(ad.starts_on) })}</span>
      </div>
      <Facts a={ad} />
      {ad.status === "review" && <p className="muted hint">{t("rest.ad.sendHint")}</p>}
      {move.isError && (
        <p className="error" role="alert">
          {t("common.error")}
        </p>
      )}
      {mode === "end" ? (
        <div className="actions" style={{ flexWrap: "wrap" }}>
          <span>{t("rest.ad.endSure")}</span>
          <button className="btn btn-small btn-primary" disabled={move.isPending} onClick={() => move.mutate("ended")}>
            {t("rest.ad.end")}
          </button>
          <button className="btn btn-small" onClick={() => setMode("view")}>
            {t("rest.ad.cancel")}
          </button>
        </div>
      ) : (
        <div className="actions">
          <button className="btn btn-small" onClick={() => setMode("edit")}>
            {t("rest.ad.edit")}
          </button>
          {ad.status !== "review" && (
            <button className="btn btn-small" disabled={move.isPending} onClick={() => move.mutate(ad.status === "paused" ? "running" : "paused")}>
              {t(ad.status === "paused" ? "rest.ad.resume" : "rest.ad.pause")}
            </button>
          )}
          <button className="btn btn-small" onClick={() => setMode("end")}>
            {t("rest.ad.end")}
          </button>
        </div>
      )}
    </section>
  );
}

/** Makes a new ad, or changes the one given. */
function AdEditor({ ad, rules, now, onDone }: { ad?: AdCampaign; rules: AdRules; now: Date; onDone: () => void }) {
  const { api } = useSession();
  const { t, money } = useI18n();
  const { id } = useRestaurant();
  const qc = useQueryClient();
  const [f, setF] = useState<AdForm>(() => (ad ? fromAd(ad) : newAd(rules, now)));
  const [problems, setProblems] = useState<AdProblems>({});
  const c = covers(f);

  const save = useMutation({
    mutationFn: async () => {
      const { error } = ad
        ? await api.catalog.PUT("/v1/restaurants/{id}/ads/{adID}", {
            params: { path: { id, adID: ad.id } },
            body: { status: "running", ...toAdInput(f) },
          })
        : await api.catalog.POST("/v1/restaurants/{id}/ads", { params: { path: { id } }, body: { ...toAdInput(f), starts_on: f.starts } });
      if (error) throw new Error(error.error.message);
    },
    onSuccess: async () => {
      await qc.invalidateQueries({ queryKey: ["ads", id] });
      onDone();
    },
  });

  function submit(e: FormEvent) {
    e.preventDefault();
    const p = checkAd(f, rules, now, !!ad);
    setProblems(p);
    if (Object.keys(p).length === 0) save.mutate();
  }
  const set = (patch: Partial<AdForm>, field: AdField) => {
    setF((o) => ({ ...o, ...patch }));
    setProblems((p) => ({ ...p, [field]: undefined }));
  };
  const note = (field: AdField, hint?: string) => {
    const p = problems[field];
    if (p)
      return (
        <span className="error hint" role="alert" style={{ margin: 0 }}>
          {t(p.key, p.vars)}
        </span>
      );
    return hint ? <span className="muted hint">{hint}</span> : null;
  };
  const row = (field: AdField, label: MessageKey, input: ReactNode, hint?: string) => (
    <div className="field">
      <label htmlFor={`ad-${field}`}>{t(label)}</label>
      {input}
      {note(field, hint)}
    </div>
  );

  return (
    <form className="card" noValidate onSubmit={submit}>
      <div className="offer-grid">
        {row(
          "bid",
          "rest.ad.bid",
          <input id="ad-bid" inputMode="decimal" value={f.bid} aria-invalid={!!problems.bid} onChange={(e) => set({ bid: e.target.value }, "bid")} />,
          t("rest.ad.bidHint"),
        )}
        {row(
          "budget",
          "rest.ad.budget",
          <input id="ad-budget" inputMode="decimal" value={f.budget} aria-invalid={!!problems.budget} onChange={(e) => set({ budget: e.target.value }, "budget")} />,
        )}
      </div>
      {c && <p className="offer-example">{t("rest.ad.covers", { count: c.taps, max: money(c.max) })}</p>}
      <fieldset className="team-set">
        <legend>{t("rest.ad.where")}</legend>
        {(["home", "search"] as const).map((k) => (
          <label key={k} className="team-role">
            <input type="checkbox" checked={f[k]} onChange={(e) => set({ [k]: e.target.checked }, "where")} />
            {t(`rest.ad.${k}` as MessageKey)}
          </label>
        ))}
        {note("where")}
      </fieldset>
      <div className="offer-grid">
        {!ad && row("starts", "rest.ad.starts", <input id="ad-starts" type="date" value={f.starts} onChange={(e) => set({ starts: e.target.value }, "starts")} />)}
        {row("ends", "rest.ad.ends", <input id="ad-ends" type="date" min={f.starts} value={f.ends} onChange={(e) => set({ ends: e.target.value }, "ends")} />)}
      </div>
      {!ad && <p className="muted hint">{t("rest.ad.sendHint")}</p>}
      {save.isError && (
        <p className="error" role="alert">
          {t("common.error")}
        </p>
      )}
      <div className="actions">
        <button className="btn btn-primary" disabled={save.isPending}>
          {t(save.isPending ? "common.wait" : ad ? "rest.ad.save" : "rest.ad.send")}
        </button>
        <button type="button" className="btn" onClick={onDone}>
          {t("rest.ad.cancel")}
        </button>
      </div>
    </form>
  );
}

function Results({ days }: { days: RestaurantAds["days"] }) {
  const { t, money, locale } = useI18n();
  const day = useDay();
  const n = (v: number) => v.toLocaleString(`${locale}-IN`);
  const sum = totals(days);
  const cells = (r: typeof sum): [MessageKey, string][] => [
    ["rest.ad.r.shown", n(r.shown)],
    ["rest.ad.r.clicks", n(r.clicks)],
    ["rest.ad.r.spend", money(r.spend_paise)],
    ["rest.ad.r.orders", n(r.orders)],
    ["rest.ad.r.sales", money(r.sales_paise)],
  ];
  return (
    <section className="card">
      <h2 style={{ marginTop: 0, fontSize: 18 }}>{t("rest.ad.results")}</h2>
      <div className="offer-results">
        {cells(sum).map(([k, v]) => (
          <div key={k}>
            <span className="muted hint">{t(k)}</span>
            <strong>{v}</strong>
          </div>
        ))}
      </div>
      <div style={{ overflowX: "auto" }}>
        <table className="ad-days">
          <thead>
            <tr>
              <th>{t("rest.ad.r.day")}</th>
              {cells(sum).map(([k]) => (
                <th key={k}>{t(k)}</th>
              ))}
            </tr>
          </thead>
          <tbody>
            {days.map((d) => (
              <tr key={d.day}>
                <th scope="row">{day(d.day)}</th>
                {cells(d).map(([k, v]) => (
                  <td key={k}>{v}</td>
                ))}
              </tr>
            ))}
          </tbody>
        </table>
      </div>
      <p className="muted hint">{t("rest.ad.r.note")}</p>
    </section>
  );
}
