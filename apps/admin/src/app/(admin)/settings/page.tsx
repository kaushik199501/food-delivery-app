"use client";

import type { DispatchSettings, PricingSettings } from "@fd/api-client";
import { useOne, useUpdate } from "@refinedev/core";
import { useState, type FormEvent } from "react";

import { ErrorNote } from "@/components/ui";

type Field = {
  key: string;
  label: string;
  hint?: string;
  unit:
    | "rupees"
    | "km"
    | "metres"
    | "seconds"
    | "minutes"
    | "hours"
    | "count"
    | "percent"
    | "text"
    | "yesno";
  optional?: boolean;
};

const PRICING: Field[] = [
  {
    key: "base_delivery_paise",
    label: "Base delivery fee",
    unit: "rupees",
    hint: "Covers the first few km",
  },
  { key: "base_distance_km", label: "Base distance", unit: "km" },
  {
    key: "per_km_paise",
    label: "Extra per km",
    unit: "rupees",
    hint: "After the base distance",
  },
  { key: "max_delivery_paise", label: "Delivery fee cap", unit: "rupees" },
  {
    key: "platform_fee_paise",
    label: "Platform fee per order",
    unit: "rupees",
  },
  {
    key: "max_delivery_distance_m",
    label: "Farthest delivery",
    unit: "metres",
    hint: "Restaurant to customer",
  },
  {
    key: "small_cart_below_paise",
    label: "Small cart below",
    unit: "rupees",
    hint: "Food totals under this pay the small-cart fee",
  },
  {
    key: "small_cart_fee_paise",
    label: "Small-cart fee",
    unit: "rupees",
    hint: "₹0 turns it off",
  },
];

const SURGE_REASONS = [
  { value: "rain", label: "Rain", shown: "Rain fee" },
  {
    value: "demand",
    label: "Rush hour / high demand",
    shown: "High demand fee",
  },
  { value: "late_night", label: "Late night", shown: "Late night fee" },
] as const;

/**
 * The surge switch is its own panel: it is flipped often (when it starts
 * raining), so it saves on its own without touching the other fees.
 */
function SurgePanel() {
  const { query } = useOne<PricingSettings & { id: string }>({
    resource: "settings",
    id: "pricing",
  });
  const { mutate, mutation } = useUpdate();
  const data = query.data?.data;
  const [fee, setFee] = useState<string | null>(null);
  const [reason, setReason] = useState<PricingSettings["surge_reason"] | null>(
    null,
  );
  const [saved, setSaved] = useState("");
  const on = !!data?.surge_on;
  const feeValue =
    fee ?? (data ? String((data.surge_fee_paise ?? 0) / 100) : "");
  const reasonValue = reason ?? data?.surge_reason ?? "rain";

  function save(surgeOn: boolean) {
    setSaved("");
    mutate(
      {
        resource: "settings",
        id: "pricing",
        values: {
          surge_on: surgeOn,
          surge_reason: reasonValue,
          surge_fee_paise: Math.round(Number(feeValue) * 100),
        },
        mutationMode: "pessimistic",
        successNotification: false,
      },
      {
        onSuccess: () => {
          setFee(null);
          setReason(null);
          setSaved(
            surgeOn
              ? "Surge fee is on for new orders (within 30 seconds)."
              : "Surge fee is off.",
          );
        },
      },
    );
  }

  return (
    <section className="panel">
      <h2>
        Surge fee{" "}
        <span className={`pill ${on ? "pill-warn" : ""}`}>
          {on ? "On" : "Off"}
        </span>
      </h2>
      <p className="muted">
        Switch on in rain or rush hours. Customers see it as its own line on the
        bill, with the reason you pick.
      </p>
      <ErrorNote error={query.error ?? mutation.error} />
      <div className="form-grid">
        <label className="field">
          <span>Extra per order</span>
          <span className="with-unit">
            <span className="unit">₹</span>
            <input
              inputMode="decimal"
              value={feeValue}
              onChange={(e) => setFee(e.target.value)}
              required
            />
          </span>
        </label>
        <label className="field">
          <span>Reason shown to customers</span>
          <select
            value={reasonValue}
            onChange={(e) =>
              setReason(e.target.value as PricingSettings["surge_reason"])
            }
          >
            {SURGE_REASONS.map((r) => (
              <option key={r.value} value={r.value}>
                {r.label} (“{r.shown}”)
              </option>
            ))}
          </select>
        </label>
      </div>
      <div className="actions">
        <button
          type="button"
          className={`btn ${on ? "" : "btn-primary"}`}
          disabled={mutation.isPending || !data}
          onClick={() => save(!on)}
        >
          {mutation.isPending ? "Saving…" : on ? "Switch off" : "Switch on"}
        </button>
        {on && (
          <button
            type="button"
            className="btn"
            disabled={mutation.isPending}
            onClick={() => save(true)}
          >
            Save fee and reason
          </button>
        )}
        {saved && <span className="ok-text">{saved}</span>}
      </div>
    </section>
  );
}

const DISPATCH: Field[] = [
  {
    key: "offer_ttl_seconds",
    label: "Time to accept an offer",
    unit: "seconds",
  },
  { key: "riders_per_round", label: "Riders offered at a time", unit: "count" },
  {
    key: "base_payout_paise",
    label: "Rider base pay per trip",
    unit: "rupees",
  },
  { key: "per_km_paise", label: "Rider pay per km", unit: "rupees" },
  { key: "min_payout_paise", label: "Minimum trip pay", unit: "rupees" },
  { key: "max_payout_paise", label: "Maximum trip pay", unit: "rupees" },
  {
    key: "surge_share_pct",
    label: "Rider's share of the surge fee",
    unit: "percent",
    hint: "Added to the trip pay when the customer paid a surge fee. Extra pay from Shifts and extra pay counts instead when it is higher.",
  },
  {
    key: "batching",
    label: "Offer a second order on the way",
    unit: "yesno",
    hint: "Only when both customers still get their food by the promised time",
  },
  {
    key: "batch_base_paise",
    label: "Pay for the second order",
    unit: "rupees",
    hint: "Plus the pay per km for the extra distance. The first order's pay never changes.",
  },
  {
    key: "batch_max_extra_m",
    label: "Longest detour for a second order",
    unit: "metres",
  },
];

// Money is stored in paise; people type rupees.
const toInput = (f: Field, v: number | string) =>
  f.unit === "rupees" ? String(Number(v) / 100) : String(v);
const fromInput = (f: Field, s: string) =>
  f.unit === "yesno"
    ? s === "true"
    : f.unit === "text"
      ? s.trim()
      : f.unit === "rupees"
        ? Math.round(Number(s) * 100)
        : Number(s);
const SUFFIX = {
  rupees: "₹",
  km: "km",
  metres: "m",
  seconds: "s",
  minutes: "min",
  hours: "h",
  count: "",
  percent: "%",
  text: "",
  yesno: "",
} as const;

const RATINGS: Field[] = [
  {
    key: "rate_days",
    label: "Days to rate an order",
    unit: "count",
    hint: "After delivery; customers can change their rating in this time",
  },
  {
    key: "tip_days",
    label: "Days to tip after delivery",
    unit: "count",
    hint: "0 turns tips after delivery off",
  },
  { key: "tip_max_paise", label: "Largest tip after delivery", unit: "rupees" },
  {
    key: "hold_reviews",
    label: "Check every review before it shows",
    unit: "yesno",
    hint: "No: only reviews with contact details or rude words wait in Reviews",
  },
];

const RESTAURANT_OPS: Field[] = [
  {
    key: "accept_minutes",
    label: "Time for the kitchen to accept",
    unit: "minutes",
    hint: "An order nobody accepts in this time is rejected and the customer refunded in full. 0 turns this off.",
  },
  {
    key: "alert_after",
    label: "Missed orders before ops is alerted",
    unit: "count",
    hint: "Shows the restaurant in Restaurant alerts so someone can call them",
  },
  {
    key: "pause_after",
    label: "Missed orders before the restaurant is paused",
    unit: "count",
    hint: "Must be more than the alert. 0 never pauses. The kitchen switches itself back on.",
  },
  { key: "window_hours", label: "Count missed orders over", unit: "hours" },
];

const SUPPORT: Field[] = [
  {
    key: "complain_hours",
    label: "Time to report food problems",
    unit: "hours",
    hint: "After delivery. Payment questions can be raised any time.",
  },
  {
    key: "auto_refund",
    label: "Refund small complaints automatically",
    unit: "yesno",
    hint: "Missing, wrong or spilled food, within the customer's monthly refund limits",
  },
  {
    key: "auto_refund_max_paise",
    label: "Largest automatic refund",
    unit: "rupees",
    hint: "Bigger claims go to a person",
  },
  {
    key: "restaurant_charge_pct",
    label: "Charged to the restaurant",
    unit: "percent",
    hint: "Of the food refunded, when the restaurant was at fault",
  },
  {
    key: "reply_hours",
    label: "We promise a reply within",
    unit: "hours",
    hint: "Shown to customers whose complaint goes to a person",
  },
];

const RIDER_RULES: Field[] = [
  {
    key: "cash_limit_paise",
    label: "Cash a rider may hold",
    unit: "rupees",
    hint: "At this much, the rider gets no cash orders until they deposit",
  },
  {
    key: "unreachable_wait_minutes",
    label: "Wait at a closed door",
    unit: "minutes",
    hint: "Before a rider can close a trip when the customer doesn't answer",
  },
  {
    key: "unreachable_min_calls",
    label: "Calls before closing",
    unit: "count",
  },
  {
    key: "return_within_m",
    label: "Return food if restaurant within",
    unit: "metres",
    hint: "Further away, the rider discards it",
  },
  {
    key: "shift_attend_pct",
    label: "Time online to count as attended",
    unit: "percent",
    hint: "Of a booked shift's hours. Below it the shift counts as missed and pays no bonus.",
  },
  {
    key: "shift_cancel_minutes",
    label: "Cancel a shift until",
    unit: "minutes",
    hint: "Before it starts",
  },
  { key: "refuse_fake_gps", label: "Refuse positions from fake GPS apps", unit: "yesno" },
  { key: "max_speed_kmh", label: "Fastest possible rider (km/h)", unit: "count", hint: "Faster moves between two positions count as false" },
  { key: "risk_signs", label: "False positions before ops checks", unit: "count", hint: "The rider then shows in Fraud checks" },
  {
    key: "at_door_m",
    label: "Rider must be this close to the door",
    unit: "metres",
  },
  {
    key: "accident_cover_paise",
    label: "Accident cover shown to riders",
    unit: "rupees",
  },
  {
    key: "hospital_cover_paise",
    label: "Hospital cover shown to riders",
    unit: "rupees",
  },
  {
    key: "insurer_name",
    label: "Insurer name",
    unit: "text",
    optional: true,
    hint: "Leave empty until the policy is signed",
  },
  {
    key: "insurance_helpline",
    label: "Insurer helpline",
    unit: "text",
    optional: true,
  },
];

const SAFEGUARDS: Field[] = [
  {
    key: "cancel_grace_seconds",
    label: "Free-cancel time after placing",
    unit: "seconds",
    hint: "Even if the restaurant accepts at once. Before it accepts, customers can always cancel.",
  },
  {
    key: "restaurant_fault_penalty_pct",
    label: "Restaurant penalty",
    unit: "percent",
    hint: "Of the food, when a restaurant cancels an order it had accepted",
  },
  {
    key: "monthly_refund_count",
    label: "Refunds per customer a month",
    unit: "count",
    hint: "Automatic refunds stop here and go to a person",
  },
  {
    key: "monthly_refund_paise",
    label: "Refund amount per customer a month",
    unit: "rupees",
  },
];

const RIDER_LEVELS: Field[] = (["silver", "gold"] as const).flatMap((l) => {
  const L = l === "silver" ? "Silver" : "Gold";
  return [
    { key: `${l}_trips`, label: `${L}: deliveries in 4 weeks`, unit: "count" },
    { key: `${l}_rating`, label: `${L}: average stars`, unit: "count", hint: "1 to 5. Counts from 5 ratings on." },
    { key: `${l}_acceptance_pct`, label: `${L}: offers accepted`, unit: "percent", hint: "Counts from 10 offers on" },
    { key: `${l}_completion_pct`, label: `${L}: deliveries finished`, unit: "percent", hint: "Trips ops had to give to someone else count against it" },
    { key: `${l}_early_days`, label: `${L}: books shifts sooner by`, unit: "count", hint: "Days" },
    { key: `${l}_bonus_pct`, label: `${L}: extra on daily bonuses`, unit: "percent" },
  ] satisfies Field[];
});

const RISK: Field[] = [
  { key: "phone_check", label: "Count new-customer coupons per phone", unit: "yesno", hint: "A second account on the same phone can't use them" },
  { key: "phone_accounts", label: "Accounts on one phone", unit: "count", hint: "This many opens a case" },
  { key: "door_accounts", label: "Accounts at one door using new-customer coupons", unit: "count", hint: "This many in 30 days opens a case" },
  { key: "refunds", label: "Refunded complaints in 30 days", unit: "count", hint: "This many opens a case, if they are also this share of orders:" },
  { key: "refund_share_pct", label: "Refunded share of orders", unit: "percent" },
];

const RIDER_PAY: Field[] = [
  { key: "weekly_on", label: "Pay riders every Monday", unit: "yesno" },
  { key: "weekly_min_paise", label: "Smallest weekly payout", unit: "rupees", hint: "Less than this waits for the next week" },
  { key: "instant_fee_paise", label: "Withdrawal fee", unit: "rupees", hint: "GST included. 0 makes it free" },
  { key: "instant_min_paise", label: "Smallest withdrawal", unit: "rupees" },
  { key: "instant_day_paise", label: "Most a rider can withdraw in a day", unit: "rupees" },
  { key: "instant_day_times", label: "Withdrawals in a day", unit: "count" },
  { key: "advance_on", label: "Offer advances", unit: "yesno" },
  { key: "advance_min_paise", label: "Smallest advance", unit: "rupees" },
  { key: "advance_max_paise", label: "Largest advance", unit: "rupees" },
  { key: "advance_pct", label: "Advance as a share of a week's earnings", unit: "percent", hint: "Of their average week over the last 4" },
  { key: "advance_after_days", label: "Days of earning before a first advance", unit: "count" },
];

function SettingsForm({
  id,
  title,
  intro,
  fields,
}: {
  id:
    | "pricing"
    | "dispatch"
    | "safeguards"
    | "rider_rules"
    | "rider_levels"
    | "rider_pay"
    | "risk"
    | "support"
    | "ratings"
    | "restaurant_ops";
  title: string;
  intro: string;
  fields: Field[];
}) {
  const { query } = useOne<
    (PricingSettings | DispatchSettings) & { id: string }
  >({ resource: "settings", id });
  const { mutate, mutation } = useUpdate();
  // Only what the admin has typed; everything else shows the saved value.
  const [edits, setEdits] = useState<Record<string, string>>({});
  const [saved, setSaved] = useState(false);
  const data = query.data?.data as Record<string, number | string> | undefined;
  const value = (f: Field) =>
    edits[f.key] ?? (data ? toInput(f, data[f.key] ?? 0) : "");

  function submit(e: FormEvent) {
    e.preventDefault();
    setSaved(false);
    const body = Object.fromEntries(
      fields.map((f) => [f.key, fromInput(f, value(f))]),
    );
    mutate(
      {
        resource: "settings",
        id,
        values: body,
        mutationMode: "pessimistic",
        successNotification: false,
      },
      {
        onSuccess: () => {
          setEdits({});
          setSaved(true);
        },
      },
    );
  }

  return (
    <form className="panel" id={id} onSubmit={submit}>
      <h2>{title}</h2>
      <p className="muted">{intro}</p>
      <ErrorNote error={query.error ?? mutation.error} />
      <div className="form-grid">
        {fields.map((f) => (
          <label key={f.key} className="field">
            <span>{f.label}</span>
            <span className="with-unit">
              {f.unit === "rupees" && <span className="unit">₹</span>}
              {f.unit === "yesno" ? (
                <select
                  value={value(f)}
                  onChange={(e) => {
                    setSaved(false);
                    setEdits((v) => ({ ...v, [f.key]: e.target.value }));
                  }}
                >
                  <option value="true">Yes</option>
                  <option value="false">No</option>
                </select>
              ) : (
                <input
                  inputMode={f.unit === "text" ? "text" : "decimal"}
                  value={value(f)}
                  onChange={(e) => {
                    setSaved(false);
                    setEdits((v) => ({ ...v, [f.key]: e.target.value }));
                  }}
                  required={!f.optional}
                />
              )}
              {f.unit !== "rupees" && SUFFIX[f.unit] && (
                <span className="unit">{SUFFIX[f.unit]}</span>
              )}
            </span>
            {f.hint && <small className="muted">{f.hint}</small>}
          </label>
        ))}
      </div>
      <div className="actions">
        <button
          className="btn btn-primary"
          disabled={mutation.isPending || !data}
        >
          {mutation.isPending ? "Saving…" : "Save"}
        </button>
        {saved && (
          <span className="ok-text">
            Saved. New orders use these within 30 seconds.
          </span>
        )}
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
      <SurgePanel />
      <SettingsForm
        id="dispatch"
        title="Rider offers and pay"
        intro="How orders are offered to riders and what each trip pays."
        fields={DISPATCH}
      />
      <SettingsForm
        id="safeguards"
        title="Cancellations and refunds"
        intro="Who pays when an order fails: before the kitchen starts, the customer gets everything back. After it starts, a customer who cancels isn't refunded and the restaurant is paid for the food; if the restaurant cancels it pays a penalty; if a rider or we cause it, the customer gets everything back and we pay the restaurant for the food."
        fields={SAFEGUARDS}
      />
      <SettingsForm
        id="support"
        title="Complaints"
        intro="How customers' complaints after delivery are handled. Small ones are refunded at once; the rest wait in the Support desk."
        fields={SUPPORT}
      />
      <SettingsForm
        id="restaurant_ops"
        title="Restaurants that don't answer"
        intro="Customers shouldn't wait for a kitchen that isn't looking. Unanswered orders are rejected and refunded; a restaurant that keeps missing orders is flagged to ops first, then paused."
        fields={RESTAURANT_OPS}
      />
      <SettingsForm
        id="ratings"
        title="Ratings and tips"
        intro="How long customers can rate an order and tip the rider afterwards, and whether reviews wait for a check."
        fields={RATINGS}
      />
      <SettingsForm
        id="rider_rules"
        title="Rider cash, closed doors and insurance"
        intro="Cash limits, what a rider must do before closing a trip the customer didn't answer, and the insurance riders see in their help page."
        fields={RIDER_RULES}
      />
      <SettingsForm
        id="rider_levels"
        title="Rider levels"
        intro="What silver and gold riders need and get. Riders move up as soon as they reach the targets and down only on a Monday. Levels never change which orders a rider is offered."
        fields={RIDER_LEVELS}
      />
      <SettingsForm
        id="rider_pay"
        title="Rider pay, withdrawals and advances"
        intro="Every Monday from 6 am riders get what we owe them, free. In between they can withdraw for a fee, or take a small advance that their next earnings pay back."
        fields={RIDER_PAY}
      />
      <SettingsForm
        id="risk"
        title="Fraud checks"
        intro="When the checks put customers in the Fraud checks queue. They only point: a person decides who is limited or blocked. The rules for riders' positions are under Rider cash, closed doors and insurance."
        fields={RISK}
      />
    </>
  );
}
