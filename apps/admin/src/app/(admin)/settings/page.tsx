"use client";

import type { DispatchSettings, PricingSettings } from "@fd/api-client";
import { useOne, useUpdate } from "@refinedev/core";
import { useState, type FormEvent } from "react";

import { ErrorNote } from "@/components/ui";

type Field = { key: string; label: string; hint?: string; unit: "rupees" | "km" | "metres" | "seconds" | "count" };

const PRICING: Field[] = [
  { key: "base_delivery_paise", label: "Base delivery fee", unit: "rupees", hint: "Covers the first few km" },
  { key: "base_distance_km", label: "Base distance", unit: "km" },
  { key: "per_km_paise", label: "Extra per km", unit: "rupees", hint: "After the base distance" },
  { key: "max_delivery_paise", label: "Delivery fee cap", unit: "rupees" },
  { key: "platform_fee_paise", label: "Platform fee per order", unit: "rupees" },
  { key: "max_delivery_distance_m", label: "Farthest delivery", unit: "metres", hint: "Restaurant to customer" },
];

const DISPATCH: Field[] = [
  { key: "offer_ttl_seconds", label: "Time to accept an offer", unit: "seconds" },
  { key: "riders_per_round", label: "Riders offered at a time", unit: "count" },
  { key: "base_payout_paise", label: "Rider base pay per trip", unit: "rupees" },
  { key: "per_km_paise", label: "Rider pay per km", unit: "rupees" },
  { key: "min_payout_paise", label: "Minimum trip pay", unit: "rupees" },
  { key: "max_payout_paise", label: "Maximum trip pay", unit: "rupees" },
];

// Money is stored in paise; people type rupees.
const toInput = (f: Field, v: number) => (f.unit === "rupees" ? String(v / 100) : String(v));
const fromInput = (f: Field, s: string) => (f.unit === "rupees" ? Math.round(Number(s) * 100) : Number(s));
const SUFFIX = { rupees: "₹", km: "km", metres: "m", seconds: "s", count: "" } as const;

function SettingsForm({ id, title, intro, fields }: { id: "pricing" | "dispatch"; title: string; intro: string; fields: Field[] }) {
  const { query } = useOne<(PricingSettings | DispatchSettings) & { id: string }>({ resource: "settings", id });
  const { mutate, mutation } = useUpdate();
  // Only what the admin has typed; everything else shows the saved value.
  const [edits, setEdits] = useState<Record<string, string>>({});
  const [saved, setSaved] = useState(false);
  const data = query.data?.data as Record<string, number> | undefined;
  const value = (f: Field) => edits[f.key] ?? (data ? toInput(f, data[f.key] ?? 0) : "");

  function submit(e: FormEvent) {
    e.preventDefault();
    setSaved(false);
    const body = Object.fromEntries(fields.map((f) => [f.key, fromInput(f, value(f))]));
    mutate(
      { resource: "settings", id, values: body, mutationMode: "pessimistic", successNotification: false },
      {
        onSuccess: () => {
          setEdits({});
          setSaved(true);
        },
      },
    );
  }

  return (
    <form className="panel" onSubmit={submit}>
      <h2>{title}</h2>
      <p className="muted">{intro}</p>
      <ErrorNote error={query.error ?? mutation.error} />
      <div className="form-grid">
        {fields.map((f) => (
          <label key={f.key} className="field">
            <span>{f.label}</span>
            <span className="with-unit">
              {f.unit === "rupees" && <span className="unit">₹</span>}
              <input
                inputMode="decimal"
                value={value(f)}
                onChange={(e) => {
                  setSaved(false);
                  setEdits((v) => ({ ...v, [f.key]: e.target.value }));
                }}
                required
              />
              {f.unit !== "rupees" && SUFFIX[f.unit] && <span className="unit">{SUFFIX[f.unit]}</span>}
            </span>
            {f.hint && <small className="muted">{f.hint}</small>}
          </label>
        ))}
      </div>
      <div className="actions">
        <button className="btn btn-primary" disabled={mutation.isPending || !data}>
          {mutation.isPending ? "Saving…" : "Save"}
        </button>
        {saved && <span className="ok-text">Saved. New orders use these within 30 seconds.</span>}
      </div>
    </form>
  );
}

export default function SettingsPage() {
  return (
    <>
      <h1>Settings</h1>
      <SettingsForm
        id="pricing"
        title="Customer fees"
        intro="What customers pay on top of the food. Taxes are fixed by law and not editable here."
        fields={PRICING}
      />
      <SettingsForm id="dispatch" title="Rider offers and pay" intro="How orders are offered to riders and what each trip pays." fields={DISPATCH} />
    </>
  );
}
