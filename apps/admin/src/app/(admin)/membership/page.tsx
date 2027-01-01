"use client";

import type { AdminMemberPlan } from "@fd/api-client";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { useState } from "react";

import { Empty, ErrorNote } from "@/components/ui";
import { hasAny } from "@/lib/access";
import { describePlan, emptyPlan, fromPlan, type PlanForm, toPlanInput } from "@/lib/memberPlans";
import { useSession } from "@/lib/session";

const inr = (p: number) => `₹${(p / 100).toLocaleString("en-IN")}`;

/** Membership plans: price, length and benefits. */
export default function MembershipPage() {
  const { api, tokens } = useSession();
  const canEdit = hasAny(tokens?.user.roles ?? [], "staff_marketing");
  const qc = useQueryClient();
  const key = ["member-plans"];
  const [form, setForm] = useState<PlanForm | null>(null);
  const [problems, setProblems] = useState<Record<string, string>>({});

  const plans = useQuery({
    queryKey: key,
    queryFn: async () => {
      const { data } = await api.orders.GET("/v1/admin/member-plans");
      if (!data) throw new Error("Could not load the plans");
      return data.plans;
    },
  });
  const refresh = () => qc.invalidateQueries({ queryKey: key });

  const save = useMutation({
    mutationFn: async (f: PlanForm) => {
      const body = toPlanInput(f);
      const res = f.id ? await api.orders.PUT("/v1/admin/member-plans/{id}", { params: { path: { id: f.id } }, body }) : await api.orders.POST("/v1/admin/member-plans", { body });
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
    mutationFn: async (p: AdminMemberPlan) => {
      const { error } = await api.orders.PUT("/v1/admin/member-plans/{id}", {
        params: { path: { id: p.id } },
        body: { ...toPlanInput(fromPlan(p)), is_active: !p.is_active },
      });
      if (error) throw new Error(error.error.message);
    },
    onMutate: async (p) => {
      await qc.cancelQueries({ queryKey: key });
      const before = qc.getQueryData<AdminMemberPlan[]>(key);
      qc.setQueryData<AdminMemberPlan[]>(key, (l) => l?.map((x) => (x.id === p.id ? { ...x, is_active: !x.is_active } : x)));
      return { before };
    },
    onError: (_e, _v, ctx) => qc.setQueryData(key, ctx?.before),
    onSettled: refresh,
  });

  const set = (patch: Partial<PlanForm>) => form && setForm({ ...form, ...patch });
  const text = (id: keyof PlanForm & string, label: string, errKey: string, hint?: string) => (
    <div className="field">
      <label htmlFor={`m-${id}`}>{label}</label>
      <input id={`m-${id}`} inputMode="decimal" value={String(form?.[id] ?? "")} placeholder={hint} onChange={(e) => set({ [id]: e.target.value })} />
      {problems[errKey] && <span className="error">{problems[errKey]}</span>}
    </div>
  );
  const list = plans.data ?? [];

  return (
    <main>
      <h1>Membership</h1>
      <p className="muted">
        Customers buy one period at a time and nothing renews by itself. Changing a plan only affects new purchases: people who already bought keep their price and benefits.
        Benefits are paid for by the platform.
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
          <h2 style={{ marginTop: 0 }}>{form.id ? `Edit ${form.name}` : "New plan"}</h2>
          <div className="field">
            <label htmlFor="m-name">Name customers see</label>
            <input id="m-name" autoFocus maxLength={40} value={form.name} placeholder="e.g. Plus monthly" onChange={(e) => set({ name: e.target.value })} />
            {problems.name && <span className="error">{problems.name}</span>}
          </div>
          <div className="row">
            {text("price", "Price with GST (₹)", "price_paise")}
            {text("days", "Days", "days")}
            {text("refundDays", "Full refund within (days, if unused)", "refund_days")}
          </div>
          <label className="check" style={{ marginBottom: 14 }}>
            <input type="checkbox" checked={form.freeDelivery} onChange={(e) => set({ freeDelivery: e.target.checked })} />
            Free delivery
          </label>
          {form.freeDelivery && text("freeDeliveryMin", "Free delivery from this much food (₹)", "free_delivery_min_paise", "Empty = every order")}
          <div className="row">
            {text("percent", "Percent off the food", "discount_bps", "Empty = none")}
            {text("maxOff", "Most it takes off an order (₹)", "discount_max_paise", "Empty = no cap")}
            {text("discountMin", "From this much food (₹)", "discount_min_paise", "Empty = every order")}
          </div>
          <label className="check" style={{ margin: "6px 0 14px" }}>
            <input type="checkbox" checked={form.isActive} onChange={(e) => set({ isActive: e.target.checked })} />
            On sale
          </label>
          {save.isError && <ErrorNote error={save.error} />}
          <div className="row">
            <button className="btn btn-primary" disabled={save.isPending}>
              {save.isPending ? "Saving…" : form.id ? "Save changes" : "Add plan"}
            </button>
            <button type="button" className="btn" onClick={() => (setForm(null), setProblems({}))}>
              Cancel
            </button>
          </div>
        </form>
      ) : canEdit ? (
        <button className="btn btn-primary" style={{ marginBottom: 16 }} onClick={() => setForm(emptyPlan)}>
          + New plan
        </button>
      ) : null}

      {plans.isLoading && <p className="muted">Loading…</p>}
      {plans.isError && <ErrorNote error={plans.error} />}
      {toggle.isError && <ErrorNote error={toggle.error} />}
      {plans.data && list.length === 0 && <Empty>No plans yet.</Empty>}

      {list.length > 0 && (
        <table className="grid">
          <thead>
            <tr>
              <th>Plan</th>
              <th>Price</th>
              <th>Members now</th>
              <th>Status</th>
              <th />
            </tr>
          </thead>
          <tbody>
            {list.map((p) => (
              <tr key={p.id}>
                <td>
                  <strong>{p.name}</strong>
                  <div className="muted">{describePlan(p)}</div>
                </td>
                <td>
                  {inr(p.price_paise)}
                  <div className="muted">{p.days} days</div>
                </td>
                <td>{p.members}</td>
                <td>
                  <span className={`pill pill-${p.is_active ? "ok" : "bad"}`}>{p.is_active ? "On sale" : "Not sold"}</span>
                </td>
                <td>
                  {canEdit && (
                    <div className="row">
                      <button className="btn btn-small" onClick={() => toggle.mutate(p)}>
                        {p.is_active ? "Stop selling" : "Sell again"}
                      </button>
                      <button className="btn btn-small" onClick={() => (setForm(fromPlan(p)), setProblems({}))}>
                        Edit
                      </button>
                    </div>
                  )}
                </td>
              </tr>
            ))}
          </tbody>
        </table>
      )}
    </main>
  );
}
