"use client";

import type { Application } from "@fd/api-client";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import Link from "next/link";
import { useParams } from "next/navigation";
import { useState } from "react";

import { ErrorNote, rupees, when } from "@/components/ui";
import { STATUS_LABEL } from "@/lib/applications";
import { useSession } from "@/lib/session";

const DOCS: Record<string, string> = {
  fssai_licence: "FSSAI certificate",
  pan_card: "PAN card",
  cancelled_cheque: "Cancelled cheque",
  gst_certificate: "GST certificate",
  shop_photo: "Restaurant photo",
};
const CHECKS: Record<string, string> = { fssai: "FSSAI", pan: "PAN", gstin: "GSTIN", bank: "Bank (₹1 credit)" };
const WARNINGS: Record<string, string> = {
  bank_name_differs: "The bank account holder's name is different from the name on the PAN.",
  no_gstin: "No GSTIN: fine for a small kitchen under the GST limit, but check the expected sales.",
};

type Decision = "request-changes" | "reject";

export default function ApplicationDetail() {
  const { id } = useParams<{ id: string }>();
  const { api } = useSession();
  const qc = useQueryClient();
  const key = ["application", id];
  const app = useQuery({
    queryKey: key,
    queryFn: async () => {
      const { data } = await api.catalog.GET("/v1/admin/applications/{id}", { params: { path: { id } } });
      if (!data) throw new Error("Could not load this sign-up");
      return data;
    },
  });
  const [deciding, setDeciding] = useState<Decision | null>(null);
  const [reason, setReason] = useState("");

  const done = (a: Application) => {
    qc.setQueryData(key, a);
    void qc.invalidateQueries({ queryKey: ["applications"] });
    setDeciding(null);
    setReason("");
  };
  const approve = useMutation({
    mutationFn: async () => {
      const { data, error } = await api.catalog.POST("/v1/admin/applications/{id}/approve", { params: { path: { id } } });
      if (!data) throw new Error(error?.error.message ?? "Approval failed");
      return data;
    },
    onSuccess: done,
  });
  const decide = useMutation({
    mutationFn: async (d: Decision) => {
      const path = d === "reject" ? "/v1/admin/applications/{id}/reject" : "/v1/admin/applications/{id}/request-changes";
      const { data, error } = await api.catalog.POST(path, { params: { path: { id } }, body: { reason } });
      if (!data) throw new Error(error?.error.message ?? "Could not save");
      return data;
    },
    onSuccess: done,
  });

  async function view(kind: string) {
    const tab = window.open("", "_blank");
    const res = await api.raw("catalog", `/v1/admin/applications/${id}/documents/${kind}`);
    if (!res.ok || !tab) return tab?.close();
    tab.location.href = URL.createObjectURL(await res.blob());
  }

  if (app.isLoading) return <p className="muted">Loading…</p>;
  if (!app.data) return <ErrorNote error={app.error} />;
  const a = app.data;
  const waiting = a.status === "submitted";

  return (
    <>
      <p>
        <Link href="/applications">‹ All sign-ups</Link>
      </p>
      <h1>{a.outlet_name || "(no name yet)"}</h1>
      <p>
        <span className={`pill pill-${a.status === "approved" ? "ok" : a.status === "rejected" ? "bad" : waiting ? "warn" : "info"}`} style={{ textTransform: "none" }}>
          {STATUS_LABEL[a.status]}
        </span>{" "}
        <span className="muted">
          {a.submitted_at && `Sent ${when(a.submitted_at)}`} {a.reviewed_at && `· reviewed ${when(a.reviewed_at)}`}
        </span>
      </p>
      {a.decision_reason && <div className="banner banner-warn">Reason given to the partner: {a.decision_reason}</div>}
      {a.status === "approved" && a.restaurant_id && (
        <p>
          Restaurant created: <Link href={`/restaurants/${a.restaurant_id}`}>open it</Link>
        </p>
      )}
      {a.warnings.filter((w) => WARNINGS[w]).map((w) => (
        <div key={w} className="banner banner-warn">{WARNINGS[w]}</div>
      ))}
      <ErrorNote error={approve.error ?? decide.error} />

      <div className="cols">
        <section className="panel">
          <h2>Restaurant</h2>
          <dl className="facts">
            <dt>Phone</dt><dd>{a.contact_phone}</dd>
            <dt>Address</dt><dd>{a.address}</dd>
            <dt>Area</dt><dd>{a.area}</dd>
            <dt>Map pin</dt>
            <dd>
              {a.location ? (
                <a href={`https://www.openstreetmap.org/?mlat=${a.location.lat}&mlon=${a.location.lng}#map=18/${a.location.lat}/${a.location.lng}`} target="_blank" rel="noreferrer">
                  {a.location.lat.toFixed(5)}, {a.location.lng.toFixed(5)}
                </a>
              ) : "—"}
            </dd>
            <dt>Cuisines</dt><dd>{a.cuisines.join(", ")}</dd>
            <dt>Cost for two</dt><dd>{rupees(a.avg_cost_for_two_paise)}</dd>
            <dt>Pure veg</dt><dd>{a.is_pure_veg ? "Yes" : "No"}</dd>
          </dl>
        </section>
        <section className="panel">
          <h2>Legal and bank</h2>
          <dl className="facts">
            <dt>FSSAI</dt><dd className="mono">{a.fssai_number}</dd>
            <dt>PAN</dt><dd className="mono">{a.pan}</dd>
            <dt>Name on PAN</dt><dd>{a.legal_name}</dd>
            <dt>GSTIN</dt><dd className="mono">{a.gstin || "—"}</dd>
            <dt>Account holder</dt><dd>{a.bank_holder_name}</dd>
            <dt>Account</dt><dd className="mono">{a.bank_account_last4 ? `•••• ${a.bank_account_last4}` : "—"}</dd>
            <dt>IFSC</dt><dd className="mono">{a.bank_ifsc}</dd>
            <dt>Agreement</dt>
            <dd>{a.accepted_at ? `${a.contract_version}, ${(a.commission_bps ?? 0) / 100}% commission, accepted ${when(a.accepted_at)}` : "Not yet"}</dd>
          </dl>
        </section>
        <section className="panel">
          <h2>Checks</h2>
          {Object.keys(a.checks).length === 0 && <p className="muted">Run when the partner sends the form.</p>}
          <ul className="plain">
            {Object.entries(a.checks).map(([k, c]) => (
              <li key={k}>
                <span className={c.status === "verified" ? "pill pill-ok" : "pill pill-bad"}>{c.status}</span> <strong>{CHECKS[k] ?? k}</strong>{" "}
                <span className="muted">{c.note}{c.simulated ? " (simulated)" : ""}</span>
              </li>
            ))}
          </ul>
          <h2>Documents</h2>
          <ul className="plain">
            {Object.entries(DOCS).map(([k, label]) => {
              const d = a.documents[k];
              return (
                <li key={k}>
                  {d ? (
                    <button className="btn btn-small" onClick={() => void view(k)}>Open {label}</button>
                  ) : (
                    <span className="muted">{label}: not uploaded</span>
                  )}
                </li>
              );
            })}
          </ul>
        </section>
      </div>

      {a.status === "approved" && !a.owner_access && (
        <div className="banner banner-warn" role="alert">
          The restaurant was created but the owner can&apos;t open it yet.{" "}
          <button className="btn btn-small" disabled={approve.isPending} onClick={() => approve.mutate()}>Try again</button>
        </div>
      )}
      {waiting && (
        <section className="panel">
          <h2>Decision</h2>
          {deciding ? (
            <form onSubmit={(e) => { e.preventDefault(); decide.mutate(deciding); }}>
              <label className="field">
                <span>{deciding === "reject" ? "Why can't we list them? The partner sees this." : "What should the partner fix? They see this."}</span>
                <textarea autoFocus rows={3} maxLength={500} value={reason} onChange={(e) => setReason(e.target.value)}
                  placeholder={deciding === "reject" ? "e.g. The FSSAI licence belongs to a different business" : "e.g. The FSSAI certificate photo is blurry; please upload a clearer one"} />
              </label>
              <div className="row">
                <button className={deciding === "reject" ? "btn btn-danger" : "btn btn-primary"} disabled={reason.trim().length < 5 || decide.isPending}>
                  {deciding === "reject" ? "Reject for good" : "Send back to partner"}
                </button>
                <button type="button" className="btn" onClick={() => setDeciding(null)}>Cancel</button>
              </div>
            </form>
          ) : (
            <div className="row">
              <button className="btn btn-ok" disabled={approve.isPending} onClick={() => approve.mutate()}>
                {approve.isPending ? "Approving…" : "Approve and create restaurant"}
              </button>
              <button className="btn" onClick={() => setDeciding("request-changes")}>Ask for changes…</button>
              <button className="btn btn-danger" onClick={() => setDeciding("reject")}>Reject…</button>
            </div>
          )}
        </section>
      )}
    </>
  );
}
