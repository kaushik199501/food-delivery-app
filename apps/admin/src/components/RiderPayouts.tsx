"use client";

import type { RiderPayout } from "@fd/api-client";
import { useQuery } from "@tanstack/react-query";
import { useState } from "react";

import { Empty, ErrorNote, Pill, rupees, when } from "@/components/ui";
import { istDate, week, weekLabel, mondayOf } from "@/lib/finance";
import { useSession } from "@/lib/session";

const KIND: Record<RiderPayout["kind"], string> = { weekly: "Weekly pay", instant: "Withdrawal", advance: "Advance" };

/** Money sent to riders in a week: weekly pay, withdrawals and advances (#52). */
export function RiderPayouts() {
  const { api } = useSession();
  const [monday, setMonday] = useState(() => mondayOf(istDate()));
  const [kind, setKind] = useState<"" | RiderPayout["kind"]>("");
  const [status, setStatus] = useState<"" | RiderPayout["status"]>("");
  const list = useQuery({
    queryKey: ["rider-payouts", monday, kind, status],
    queryFn: async () => {
      const { data, error } = await api.ledger.GET("/v1/ledger/admin/rider-payouts", {
        params: { query: { week: monday, kind: kind || undefined, status: status || undefined } },
        cache: "no-store",
      });
      if (!data) throw new Error((error as { error?: { message?: string } } | undefined)?.error?.message ?? "Could not load rider payouts");
      return data;
    },
  });
  const d = list.data;
  return (
    <>
      <p className="muted">
        Every Monday from 6 am riders get what we owe them, less the cash they hold and any advance. Withdrawals and advances go out when a rider asks. A payout the bank refuses is
        put back on the rider&apos;s balance. Fees and limits are in Settings.
      </p>
      <div className="filters">
        <button className="btn btn-small" onClick={() => setMonday(week(monday, -1).start)} aria-label="Previous week">
          ‹
        </button>
        <strong>{weekLabel(monday)}</strong>
        <button className="btn btn-small" onClick={() => setMonday(week(monday, 1).start)} disabled={week(monday, 1).start > istDate()} aria-label="Next week">
          ›
        </button>
        <select aria-label="Kind" value={kind} onChange={(e) => setKind(e.target.value as typeof kind)}>
          <option value="">All kinds</option>
          <option value="weekly">Weekly pay</option>
          <option value="instant">Withdrawals</option>
          <option value="advance">Advances</option>
        </select>
        <select aria-label="Status" value={status} onChange={(e) => setStatus(e.target.value as typeof status)}>
          <option value="">Any status</option>
          <option value="paid">Paid</option>
          <option value="sending">Waiting for the bank</option>
          <option value="failed">Refused</option>
        </select>
      </div>
      <ErrorNote error={list.error} />
      {d && (
        <p>
          <strong>{rupees(d.paid_paise)}</strong> paid this week, {rupees(d.fee_paise)} in fees.{d.sending > 0 ? ` ${d.sending} waiting for the bank.` : ""}{" "}
          <strong>{rupees(d.advances_paise)}</strong> lent to riders and not paid back yet.
        </p>
      )}
      {d && d.payouts.length === 0 ? (
        <Empty>No rider payouts match.</Empty>
      ) : d ? (
        <table className="grid">
          <thead>
            <tr>
              <th>Rider</th>
              <th>Kind</th>
              <th>When</th>
              <th className="num">Amount</th>
              <th className="num">Fee</th>
              <th className="num">Sent</th>
              <th>Bank</th>
              <th>Status</th>
            </tr>
          </thead>
          <tbody>
            {d.payouts.map((p) => (
              <tr key={p.id}>
                <td>
                  {p.rider_name ?? "Rider"}
                  <div className="muted code">{p.rider_id.slice(0, 8)}</div>
                </td>
                <td>{KIND[p.kind]}</td>
                <td>{when(p.created_at)}</td>
                <td className="num">{rupees(p.amount_paise)}</td>
                <td className="num">{p.fee_paise ? rupees(p.fee_paise) : "—"}</td>
                <td className="num">{rupees(p.pay_paise)}</td>
                <td>
                  •••• {p.bank_last4}
                  {p.reference ? <div className="muted code">{p.reference}</div> : null}
                </td>
                <td>
                  <Pill
                    value={p.status === "failed" ? "failed" : p.status === "paid" ? "paid" : "pending"}
                    label={p.status === "sending" ? "waiting for the bank" : p.status === "failed" ? "refused" : "paid"}
                  />
                  {p.failure ? <div className="muted">{p.failure}</div> : null}
                </td>
              </tr>
            ))}
          </tbody>
        </table>
      ) : null}
    </>
  );
}
