"use client";

import type { Payout } from "@fd/api-client";
import { useQuery } from "@tanstack/react-query";
import { useState } from "react";

import { useI18n } from "@/lib/i18n";
import { breakdown, invoiceFile, saveBlob, statusOf, type Row } from "@/lib/payouts";
import { useRestaurant } from "@/lib/restaurant";
import { useSession } from "@/lib/session";

/** Payouts (#25): what the next Monday payout looks like so far, and past payouts with invoices. */
export default function PayoutsPage() {
  const { api } = useSession();
  const { t, locale } = useI18n();
  const restaurant = useRestaurant();
  const day = (d: string) => new Intl.DateTimeFormat(`${locale}-IN`, { day: "numeric", month: "short" }).format(new Date(`${d}T12:00:00+05:30`));

  const data = useQuery({
    queryKey: ["payouts", restaurant.id],
    queryFn: async () => {
      const { data, error } = await api.ledger.GET("/v1/ledger/restaurants/{restaurantID}/payouts", {
        params: { path: { restaurantID: restaurant.id } },
        cache: "no-store",
      });
      if (error) throw new Error(error.error.message);
      return data;
    },
    enabled: restaurant.isOwner,
  });

  if (!restaurant.isOwner) {
    return (
      <main className="page">
        <h1 style={{ marginTop: 0 }}>{t("rest.pay.title")}</h1>
        <p className="muted">{t("rest.pay.ownerOnly")}</p>
      </main>
    );
  }
  const up = data.data?.upcoming;
  return (
    <main className="page" style={{ maxWidth: 720 }}>
      <h1 style={{ marginTop: 0 }}>{t("rest.pay.title")}</h1>
      <p className="muted">{t("rest.pay.hint")}</p>
      {data.isError && <p className="error">{t("common.error")}</p>}
      {data.isPending && <p className="muted">{t("common.wait")}</p>}
      {up && (
        <section className="card">
          <div className="card-head">
            <h2 style={{ margin: 0 }}>{t("rest.pay.next.title")}</h2>
            <span className="muted">{t("rest.pay.next.when", { date: day(up.next_run_on) })}</span>
          </div>
          {up.orders === 0 && up.adjustments_paise === 0 && up.ads_paise === 0 ? (
            <p className="muted">{t("rest.pay.next.none")}</p>
          ) : (
            <>
              <p style={{ margin: 0 }}>{t("rest.pay.orders", { count: up.orders })}</p>
              <Breakdown rows={breakdown(up)} />
              <p className="muted" style={{ margin: 0 }}>{t("rest.pay.estimate")}</p>
            </>
          )}
          {!up.bank_account_last4 && <p className="banner banner-warn">{t("rest.pay.noBank")}</p>}
          {!up.has_pan && <p className="banner banner-warn">{t("rest.pay.noPan")}</p>}
          {up.bank_account_last4 && <p className="muted">{t("rest.pay.bank", { last4: up.bank_account_last4 })}</p>}
        </section>
      )}
      {data.data && (
        <>
          <h2>{t("rest.pay.past")}</h2>
          {data.data.payouts.length === 0 ? <p className="muted">{t("rest.pay.none")}</p> : data.data.payouts.map((p) => <PastPayout key={p.id} p={p} day={day} />)}
          <p className="muted">{t("rest.pay.gstNote")}</p>
        </>
      )}
    </main>
  );
}

function Breakdown({ rows }: { rows: Row[] }) {
  const { t, money } = useI18n();
  return (
    <table className="money">
      <tbody>
        {rows.map((r) => (
          <tr key={r.key} className={r.strong ? "total" : undefined}>
            <td>{t(r.key)}</td>
            <td>{r.paise < 0 ? `− ${money(-r.paise)}` : money(r.paise)}</td>
          </tr>
        ))}
      </tbody>
    </table>
  );
}

function PastPayout({ p, day }: { p: Payout; day: (d: string) => string }) {
  const { api } = useSession();
  const { t, money } = useI18n();
  const [open, setOpen] = useState(false);
  const [problem, setProblem] = useState(false);
  const status = statusOf(p.status);

  async function get(kind: "pdf" | "csv") {
    setProblem(false);
    const path = { params: { path: { payoutID: p.id } }, parseAs: "blob" as const, cache: "no-store" as const };
    const res =
      kind === "pdf"
        ? await api.ledger.GET("/v1/ledger/payouts/{payoutID}/invoice.pdf", path)
        : await api.ledger.GET("/v1/ledger/payouts/{payoutID}/lines.csv", path);
    if (!(res.data instanceof Blob)) return setProblem(true);
    saveBlob(res.data, kind === "pdf" ? invoiceFile(p.invoice_no) : `orders-${p.period_start}.csv`);
  }

  return (
    <section className="card">
      <button
        className="card-head"
        onClick={() => setOpen(!open)}
        aria-expanded={open}
        style={{ width: "100%", background: "none", border: 0, padding: 0, cursor: "pointer", textAlign: "left", font: "inherit" }}
      >
        <span>
          <strong>{t("rest.pay.week", { from: day(p.period_start), to: day(p.period_end) })}</strong>{" "}
          <span className="muted">· {t("rest.pay.orders", { count: p.orders })}</span>
        </span>
        <span>
          <strong>{money(p.pay_paise)}</strong> <span className={status.cls}>{t(status.key)}</span>
        </span>
      </button>
      {open && (
        <>
          <Breakdown rows={breakdown(p)} />
          {p.reference && <p className="muted">{t("rest.pay.utr", { ref: p.reference })}</p>}
        </>
      )}
      <div className="row-actions">
        <button className="btn btn-small" onClick={() => void get("pdf")}>
          {t("rest.pay.invoice")} · {p.invoice_no}
        </button>
        <button className="btn btn-small" onClick={() => void get("csv")}>
          {t("rest.pay.statement")}
        </button>
      </div>
      {problem && <p className="error">{t("rest.pay.download")}</p>}
    </section>
  );
}
