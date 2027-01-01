"use client";

import type { ReferralRules } from "@fd/api-client";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import Link from "next/link";
import { useState } from "react";

import { Empty, ErrorNote } from "@/components/ui";
import { hasAny } from "@/lib/access";
import { fromRules, type RulesForm, toRules } from "@/lib/referralRules";
import { useSession } from "@/lib/session";

const inr = (p: number) => `₹${(p / 100).toLocaleString("en-IN")}`;
const PAGE = 25;

const WHY = { same_address: "Same address as the friend", same_phone: "Same phone as the friend", limited_account: "One account is limited or blocked" } as const;

/** Invites: what each side gets, how it went this month, and the ones the self-referral check stopped. */
export default function ReferralsPage() {
  const { api, tokens } = useSession();
  const canEdit = hasAny(tokens?.user.roles ?? [], "staff_marketing");
  const qc = useQueryClient();
  const [page, setPage] = useState(0);
  const [form, setForm] = useState<RulesForm | null>(null);
  const report = useQuery({
    queryKey: ["referrals", page],
    placeholderData: (old) => old,
    queryFn: async () => {
      const { data } = await api.orders.GET("/v1/admin/referrals", { params: { query: { limit: PAGE, offset: page * PAGE } } });
      if (!data) throw new Error("Could not load the invites");
      return data;
    },
  });
  const refresh = () => qc.invalidateQueries({ queryKey: ["referrals"] });
  const save = useMutation({
    mutationFn: async (r: ReferralRules) => {
      const { error } = await api.orders.PUT("/v1/admin/referrals/rules", { body: r });
      if (error) throw new Error(error.error.message);
    },
    onSuccess: async () => {
      await refresh();
      setForm(null);
    },
  });
  const allow = useMutation({
    mutationFn: async (id: string) => {
      const { error } = await api.orders.POST("/v1/admin/referrals/{id}/allow", { params: { path: { id } } });
      if (error) throw new Error(error.error.message);
    },
    onSettled: refresh,
  });

  const r = report.data;
  const f = form ?? (r ? fromRules(r.rules) : null);
  const set = (patch: Partial<RulesForm>) => f && setForm({ ...f, ...patch });
  const text = (id: Exclude<keyof RulesForm, "enabled">, label: string) => (
    <div className="field">
      <label htmlFor={`r-${id}`}>{label}</label>
      <input id={`r-${id}`} inputMode="decimal" disabled={!canEdit} value={f?.[id] ?? ""} onChange={(e) => set({ [id]: e.target.value })} />
    </div>
  );

  return (
    <main>
      <h1>Invites</h1>
      <p className="muted">
        A new customer uses a friend&apos;s code before their first order. When their first delivery that is big enough arrives, both get wallet credit, paid for by the platform.
        Changes apply to codes used from now on.
      </p>
      {report.isLoading && <p className="muted">Loading…</p>}
      {report.isError && <ErrorNote error={report.error} />}
      {r && f && (
        <>
          <form
            className="panel"
            style={{ maxWidth: 680, marginBottom: 16 }}
            onSubmit={(e) => {
              e.preventDefault();
              save.mutate(toRules(f));
            }}
          >
            <h2 style={{ marginTop: 0 }}>Rules</h2>
            <label className="check" style={{ marginBottom: 14 }}>
              <input type="checkbox" disabled={!canEdit} checked={f.enabled} onChange={(e) => set({ enabled: e.target.checked })} />
              Customers can invite friends
            </label>
            <div className="row">
              {text("friend", "New customer gets (₹)")}
              {text("referrer", "Friend who invited gets (₹)")}
              {text("minOrder", "First order of at least (₹)")}
            </div>
            <div className="row">
              {text("days", "Days to order")}
              {text("limit", "Friends that pay, a month")}
            </div>
            {save.isError && <ErrorNote error={save.error} />}
            {canEdit && (
              <button className="btn btn-primary" disabled={!form || save.isPending}>
                {save.isPending ? "Saving…" : "Save rules"}
              </button>
            )}
          </form>

          <h2>Last 30 days</h2>
          <table className="grid" style={{ maxWidth: 680, marginBottom: 24 }}>
            <thead>
              <tr>
                <th>Used a code</th>
                <th>Rewarded</th>
                <th>Refused</th>
                <th>Paid to new customers</th>
                <th>Paid to those who invited</th>
              </tr>
            </thead>
            <tbody>
              <tr>
                <td>{r.last_30_days.joined}</td>
                <td>{r.last_30_days.rewarded}</td>
                <td>{r.last_30_days.refused}</td>
                <td>{inr(r.last_30_days.friend_paise)}</td>
                <td>{inr(r.last_30_days.referrer_paise)}</td>
              </tr>
            </tbody>
          </table>

          <h2>Refused as self-referrals</h2>
          <p className="muted">These look like one person inviting themselves. Pay it if they are really two people, such as flatmates.</p>
          {allow.isError && <ErrorNote error={allow.error} />}
          {r.refused.length === 0 && <Empty>Nothing refused.</Empty>}
          {r.refused.length > 0 && (
            <table className="grid">
              <thead>
                <tr>
                  <th>When</th>
                  <th>Order</th>
                  <th>Why</th>
                  <th>Rewards</th>
                  <th />
                </tr>
              </thead>
              <tbody>
                {r.refused.map((x) => (
                  <tr key={x.id}>
                    <td>{new Date(x.at).toLocaleString("en-IN", { dateStyle: "medium", timeStyle: "short" })}</td>
                    <td>
                      <Link href={`/orders/${x.order_id}`}>{x.order_code}</Link>
                    </td>
                    <td>{WHY[x.reason]}</td>
                    <td>{inr(x.paise)}</td>
                    <td>
                      {canEdit && (
                        <button className="btn btn-small" disabled={allow.isPending} onClick={() => allow.mutate(x.id)}>
                          Pay both
                        </button>
                      )}
                    </td>
                  </tr>
                ))}
              </tbody>
            </table>
          )}
          {(page > 0 || r.has_more) && (
            <div className="row" style={{ marginTop: 12 }}>
              <button className="btn btn-small" disabled={page === 0} onClick={() => setPage(page - 1)}>
                Newer
              </button>
              <button className="btn btn-small" disabled={!r.has_more} onClick={() => setPage(page + 1)}>
                Older
              </button>
            </div>
          )}
        </>
      )}
    </main>
  );
}
