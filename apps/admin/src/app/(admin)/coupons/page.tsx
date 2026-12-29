"use client";

import type { Coupon } from "@fd/api-client";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { useState } from "react";

import { Empty, ErrorNote, when } from "@/components/ui";
import { type CouponForm, couponStatus, describe, emptyCoupon, fromCoupon, KINDS, toCouponInput } from "@/lib/coupons";
import { hasAny } from "@/lib/access";
import { useSession } from "@/lib/session";

const STATUS: Record<ReturnType<typeof couponStatus>, { label: string; tone: string }> = {
  live: { label: "Live", tone: "ok" },
  scheduled: { label: "Scheduled", tone: "info" },
  ended: { label: "Ended", tone: "warn" },
  used_up: { label: "All uses taken", tone: "warn" },
  off: { label: "Switched off", tone: "bad" },
};

const inr = (p: number) => `₹${(p / 100).toLocaleString("en-IN")}`;

/** Coupons: who pays, how much off, for whom, and how often. */
export default function CouponsPage() {
  const { api, tokens } = useSession();
  const qc = useQueryClient();
  const key = ["coupons"];
  const [form, setForm] = useState<CouponForm | null>(null);
  const [problems, setProblems] = useState<Record<string, string>>({});

  const coupons = useQuery({
    queryKey: key,
    queryFn: async () => {
      const { data } = await api.orders.GET("/v1/admin/coupons");
      if (!data) throw new Error("Could not load coupons");
      return data.coupons;
    },
  });
  const restaurants = useQuery({
    queryKey: ["admin-restaurants-all"],
    queryFn: async () => {
      const { data } = await api.catalog.GET("/v1/admin/restaurants", { params: { query: { limit: 100 } } });
      return data?.restaurants ?? [];
    },
    staleTime: 5 * 60_000,
  });
  const nameOf = (id: string | null) => (id ? (restaurants.data?.find((r) => r.id === id)?.name ?? "a restaurant") : "every restaurant");
  const refresh = () => qc.invalidateQueries({ queryKey: key });

  const save = useMutation({
    mutationFn: async (f: CouponForm) => {
      const body = toCouponInput(f);
      const res = f.id
        ? await api.orders.PUT("/v1/admin/coupons/{couponID}", { params: { path: { couponID: f.id } }, body })
        : await api.orders.POST("/v1/admin/coupons", { body });
      if (res.error) {
        if (res.error.error.fields) setProblems(res.error.error.fields);
        throw new Error(res.error.error.fields ? "Please fix the marked fields." : res.error.error.message);
      }
    },
    onMutate: () => setProblems({}),
    onSuccess: () => {
      setForm(null);
      void refresh();
    },
  });

  // Optimistic: the switch flips at once and flips back if saving fails.
  const toggle = useMutation({
    mutationFn: async (c: Coupon) => {
      const { error } = await api.orders.PUT("/v1/admin/coupons/{couponID}", {
        params: { path: { couponID: c.id } },
        body: { ...toCouponInput(fromCoupon(c)), is_active: !c.is_active },
      });
      if (error) throw new Error(error.error.message);
    },
    onMutate: async (c) => {
      await qc.cancelQueries({ queryKey: key });
      const before = qc.getQueryData<Coupon[]>(key);
      qc.setQueryData<Coupon[]>(key, (l) => l?.map((x) => (x.id === c.id ? { ...x, is_active: !x.is_active } : x)));
      return { before };
    },
    onError: (_e, _v, ctx) => qc.setQueryData(key, ctx?.before),
    onSettled: refresh,
  });

  const err = (k: string) => problems[k] && <span className="error">{problems[k]}</span>;
  const kind = KINDS.find((k) => k.value === form?.kind);
  const list = coupons.data ?? [];
  const set = (patch: Partial<CouponForm>) => form && setForm({ ...form, ...patch });

  return (
    <main>
      <h1>Coupons</h1>
      <p className="muted">
        Public coupons are listed in the customer&apos;s cart with what they save; private ones work only when typed. A coupon the restaurant pays
        for comes out of that restaurant&apos;s payout. Cancelled orders give the use back.
      </p>

      {form ? (
        <form
          className="panel"
          style={{ maxWidth: 680, marginBottom: 16 }}
          onSubmit={(e) => {
            e.preventDefault();
            save.mutate(form);
          }}
        >
          <h2 style={{ marginTop: 0 }}>{form.id ? `Edit ${form.code}` : "New coupon"}</h2>
          <div className="row">
            <div className="field">
              <label htmlFor="c-code">Code</label>
              <input
                id="c-code"
                autoFocus={!form.id}
                disabled={!!form.id}
                maxLength={20}
                value={form.code}
                placeholder="e.g. FEAST100"
                onChange={(e) => set({ code: e.target.value.replace(/[^a-z0-9]/gi, "").toUpperCase() })}
              />
              <span className="muted">{form.id ? "Codes can't change once made." : "Letters and digits, 3 to 20."}</span>
              {err("code")}
            </div>
            <div className="field" style={{ flex: 2 }}>
              <label htmlFor="c-title">Title customers see</label>
              <input id="c-title" maxLength={60} value={form.title} placeholder="e.g. ₹100 off on ₹499 and above" onChange={(e) => set({ title: e.target.value })} />
              {err("title")}
            </div>
          </div>
          <div className="field">
            <label htmlFor="c-desc">Details (optional)</label>
            <input id="c-desc" maxLength={200} value={form.description} onChange={(e) => set({ description: e.target.value })} />
            {err("description")}
          </div>
          <div className="field">
            <label htmlFor="c-kind">Discount</label>
            <select id="c-kind" value={form.kind} onChange={(e) => set({ kind: e.target.value as CouponForm["kind"] })}>
              {KINDS.map((k) => (
                <option key={k.value} value={k.value}>
                  {k.label}
                </option>
              ))}
            </select>
            <span className="muted">{kind?.hint}</span>
            {err("kind")}
          </div>
          <div className="row">
            {form.kind !== "free_delivery" && (
              <div className="field">
                <label htmlFor="c-amount">{form.kind === "percent" ? "Percent off" : "Amount off (₹)"}</label>
                <input id="c-amount" inputMode="decimal" value={form.amount} onChange={(e) => set({ amount: e.target.value })} />
                {err("value")}
              </div>
            )}
            {form.kind === "percent" && (
              <div className="field">
                <label htmlFor="c-max">Most it takes off (₹)</label>
                <input id="c-max" inputMode="decimal" value={form.maxOff} placeholder="Empty = no cap" onChange={(e) => set({ maxOff: e.target.value })} />
                {err("max_discount_paise")}
              </div>
            )}
            <div className="field">
              <label htmlFor="c-min">Minimum food total (₹)</label>
              <input id="c-min" inputMode="decimal" value={form.minOrder} placeholder="Empty = any order" onChange={(e) => set({ minOrder: e.target.value })} />
              {err("min_order_paise")}
            </div>
          </div>
          <div className="row">
            <div className="field">
              <label htmlFor="c-funded">Who pays for it</label>
              <select
                id="c-funded"
                value={form.kind === "free_delivery" ? "platform" : form.fundedBy}
                disabled={form.kind === "free_delivery"}
                onChange={(e) => set({ fundedBy: e.target.value as CouponForm["fundedBy"] })}
              >
                <option value="platform">We do (platform)</option>
                <option value="restaurant">The restaurant</option>
              </select>
              {err("funded_by")}
            </div>
            <div className="field">
              <label htmlFor="c-rest">Restaurant</label>
              <select id="c-rest" value={form.restaurantId} onChange={(e) => set({ restaurantId: e.target.value })}>
                <option value="">{form.fundedBy === "restaurant" && form.kind !== "free_delivery" ? "Choose a restaurant…" : "Every restaurant"}</option>
                {(restaurants.data ?? []).map((r) => (
                  <option key={r.id} value={r.id}>
                    {r.name} · {r.area}
                  </option>
                ))}
              </select>
              {err("restaurant_id")}
            </div>
          </div>
          <div className="row">
            <div className="field">
              <label htmlFor="c-per">Uses per customer</label>
              <input id="c-per" inputMode="numeric" value={form.perUser} onChange={(e) => set({ perUser: e.target.value })} />
              {err("per_user_limit")}
            </div>
            <div className="field">
              <label htmlFor="c-total">Uses in all</label>
              <input id="c-total" inputMode="numeric" value={form.totalLimit} placeholder="Empty = no limit" onChange={(e) => set({ totalLimit: e.target.value })} />
              {err("total_limit")}
            </div>
          </div>
          <div className="row">
            <div className="field">
              <label htmlFor="c-start">Starts (optional)</label>
              <input id="c-start" type="datetime-local" value={form.startsAt} onChange={(e) => set({ startsAt: e.target.value })} />
            </div>
            <div className="field">
              <label htmlFor="c-end">Ends (optional)</label>
              <input id="c-end" type="datetime-local" value={form.endsAt} onChange={(e) => set({ endsAt: e.target.value })} />
              {err("ends_at")}
            </div>
          </div>
          <label className="row">
            <input type="checkbox" checked={form.firstOrderOnly} onChange={(e) => set({ firstOrderOnly: e.target.checked })} />
            First order only
          </label>
          <label className="row">
            <input type="checkbox" checked={form.isPublic} onChange={(e) => set({ isPublic: e.target.checked })} />
            Show it in the cart (otherwise it works only when typed)
          </label>
          <label className="row" style={{ marginBottom: 14 }}>
            <input type="checkbox" checked={form.isActive} onChange={(e) => set({ isActive: e.target.checked })} />
            Switched on
          </label>
          {save.isError && <ErrorNote error={save.error} />}
          <div className="row">
            <button className="btn btn-primary" disabled={save.isPending}>
              {save.isPending ? "Saving…" : form.id ? "Save changes" : "Add coupon"}
            </button>
            <button type="button" className="btn" onClick={() => (setForm(null), setProblems({}))}>
              Cancel
            </button>
          </div>
        </form>
      ) : (
        <button className="btn btn-primary" style={{ marginBottom: 16 }} onClick={() => setForm(emptyCoupon)}>
          + New coupon
        </button>
      )}

      {coupons.isLoading && <p className="muted">Loading…</p>}
      {coupons.isError && <ErrorNote error={coupons.error} />}
      {toggle.isError && <ErrorNote error={toggle.error} />}
      {!coupons.isLoading && list.length === 0 && <Empty>No coupons yet.</Empty>}

      {list.length > 0 && (
        <table className="grid">
          <thead>
            <tr>
              <th>Code</th>
              <th>Offer</th>
              <th>Where · who pays</th>
              <th>Limits</th>
              <th>Used</th>
              <th>Status</th>
              <th />
            </tr>
          </thead>
          <tbody>
            {list.map((c) => {
              const st = STATUS[couponStatus(c)];
              return (
                <tr key={c.id}>
                  <td>
                    <strong>{c.code}</strong>
                    {!c.is_public && <div className="muted">Private</div>}
                  </td>
                  <td>
                    {c.title}
                    <div className="muted">{describe(c)}</div>
                  </td>
                  <td>
                    {nameOf(c.restaurant_id)}
                    <div className="muted">{c.funded_by === "restaurant" ? "Restaurant pays" : "We pay"}</div>
                    {c.self_serve && <div className="muted">{c.stopped ? "Made by the restaurant; we stopped it" : "Made by the restaurant"}</div>}
                  </td>
                  <td className="muted">
                    {c.per_user_limit} per customer{c.total_limit ? ` · ${c.total_limit} in all` : ""}
                    {c.first_order_only && " · first order"}
                    {c.new_here_only && " · new to the restaurant"}
                    {c.ends_at && <div>Until {when(c.ends_at)}</div>}
                  </td>
                  <td>
                    {c.uses}
                    {c.discount_given_paise > 0 && <div className="muted">{inr(c.discount_given_paise)} off in all</div>}
                  </td>
                  <td>
                    <span className={`pill pill-${st.tone}`}>{st.label}</span>
                  </td>
                  <td>
                    <div className="row">
                      <button className="btn btn-small" onClick={() => toggle.mutate(c)}>
                        {c.is_active ? "Switch off" : "Switch on"}
                      </button>
                      <button className="btn btn-small" onClick={() => (setForm(fromCoupon(c)), setProblems({}))}>
                        Edit
                      </button>
                    </div>
                  </td>
                </tr>
              );
            })}
          </tbody>
        </table>
      )}
      <Limits canEdit={hasAny(tokens?.user.roles ?? [], "staff_marketing")} />
    </main>
  );
}

type LimitField = "max_percent" | "max_off" | "max_live" | "max_days";
const LIMITS: [LimitField, string, number, number][] = [
  ["max_percent", "Highest percent off", 5, 100],
  ["max_off", "Most off one order (₹)", 10, 500],
  ["max_live", "Offers at once, per outlet", 1, 20],
  ["max_days", "Longest offer (days)", 1, 365],
];

/** What owners may do with the offers they make themselves (#45). */
function Limits({ canEdit }: { canEdit: boolean }) {
  const { api } = useSession();
  const qc = useQueryClient();
  const key = ["offer-limits"];
  const q = useQuery({
    queryKey: key,
    queryFn: async () => {
      const { data } = await api.orders.GET("/v1/admin/coupons/limits");
      if (!data) throw new Error("Could not load the limits");
      return data;
    },
  });
  const [form, setForm] = useState<{ enabled: boolean; n: Record<LimitField, string> } | null>(null); // null: as saved
  const save = useMutation({
    mutationFn: async (f: NonNullable<typeof form>) => {
      const { data, error } = await api.orders.PUT("/v1/admin/coupons/limits", {
        body: {
          enabled: f.enabled,
          max_percent: Number(f.n.max_percent),
          max_off_paise: Math.round(Number(f.n.max_off) * 100),
          max_live: Number(f.n.max_live),
          max_days: Number(f.n.max_days),
        },
      });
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
  const f = form ?? {
    enabled: d.enabled,
    n: { max_percent: String(d.max_percent), max_off: String(d.max_off_paise / 100), max_live: String(d.max_live), max_days: String(d.max_days) },
  };
  return (
    <form
      className="panel"
      style={{ maxWidth: 680, marginTop: 24 }}
      onSubmit={(e) => {
        e.preventDefault();
        save.mutate(f);
      }}
    >
      <h2 style={{ marginTop: 0 }}>Offers restaurants make</h2>
      <p className="muted">
        Owners make and pay for their own offers inside these limits. New limits don&apos;t touch offers already running. An offer you switch off
        above can only be switched on again here.
      </p>
      <label className="check" style={{ marginBottom: 14 }}>
        <input type="checkbox" disabled={!canEdit} checked={f.enabled} onChange={(e) => setForm({ ...f, enabled: e.target.checked })} />
        Restaurants can make new offers
      </label>
      <div style={{ display: "grid", gridTemplateColumns: "repeat(auto-fit, minmax(200px, 1fr))", gap: "0 12px", alignItems: "end" }}>
        {LIMITS.map(([k, label, min, max]) => (
          <div className="field" key={k}>
            <label htmlFor={`limit-${k}`}>{label}</label>
            <input
              id={`limit-${k}`}
              type="number"
              required
              min={min}
              max={max}
              disabled={!canEdit}
              value={f.n[k]}
              onChange={(e) => setForm({ ...f, n: { ...f.n, [k]: e.target.value } })}
            />
          </div>
        ))}
      </div>
      {save.isError && <ErrorNote error={save.error} />}
      {canEdit && (
        <button className="btn btn-primary" disabled={!form || save.isPending}>
          {save.isPending ? "Saving…" : "Save limits"}
        </button>
      )}
    </form>
  );
}
