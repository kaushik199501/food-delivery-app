"use client";

import type { Application, ApplicationInput } from "@fd/api-client";
import type { MessageKey } from "@fd/i18n";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import dynamic from "next/dynamic";
import Link from "next/link";
import { useRouter } from "next/navigation";
import { useEffect, useState, type ReactNode } from "react";

import { LanguagePicker } from "@/components/LanguagePicker";
import { restaurantIds } from "@/lib/board";
import { useI18n } from "@/lib/i18n";
import {
  checkStep,
  DOC_KINDS,
  DOC_TYPES,
  firstStep,
  MAX_DOC_BYTES,
  requiredDocs,
  STEPS,
  stepOf,
  toForm,
  toInput,
  type DocKind,
  type Form,
  type Problems,
  type Step,
} from "@/lib/onboarding";
import { useSession } from "@/lib/session";

const PinMap = dynamic(() => import("@/components/PinMap").then((m) => m.PinMap), { ssr: false });

const KEY = ["application"];

/** Thrown for a 422 so the form can mark the fields. */
class FormProblems extends Error {
  constructor(public fields: Problems) {
    super("form problems");
  }
}

type Api = ReturnType<typeof useSession>["api"];

async function load(api: Api): Promise<Application> {
  const { data, error } = await api.catalog.GET("/v1/partner/application");
  if (!data) throw new Error(error?.error.message ?? "could not load");
  return data;
}

function fail(error: { error: { code: string; message: string; fields?: Record<string, string> } } | undefined): never {
  if (error?.error.fields) throw new FormProblems(error.error.fields);
  throw new Error(error?.error.message ?? "failed");
}

export default function OnboardingPage() {
  const { api, session, tokens, ready } = useSession();
  const { t } = useI18n();
  const router = useRouter();

  useEffect(() => {
    if (ready && !tokens) router.replace("/login");
  }, [ready, tokens, router]);

  const app = useQuery({ queryKey: KEY, queryFn: () => load(api), enabled: !!tokens });

  // An owner adding one more outlet can go back to the ones they run (#44).
  const hasOutlet = restaurantIds(tokens?.user.roles ?? []).length > 0;
  const header = (
    <header className="topbar">
      <span className="name">{t("onb.title")}</span>
      {hasOutlet && (
        <Link className="btn btn-small" href="/">
          {t("rest.outlet.back")}
        </Link>
      )}
      <LanguagePicker />
      <button className="btn btn-small" onClick={() => void session.logout().then(() => router.replace("/login"))}>
        {t("rest.logout")}
      </button>
    </header>
  );

  if (!ready || !tokens || app.isLoading) return <p className="page muted">{t("common.wait")}</p>;
  if (!app.data) {
    return (
      <>
        {header}
        <main className="page">
          <p className="error" role="alert">{t("common.error")}</p>
          <button className="btn" onClick={() => void app.refetch()}>{t("common.retry")}</button>
        </main>
      </>
    );
  }
  const a = app.data;
  return (
    <>
      {header}
      <main className="page onb">
        {a.status === "submitted" && <Submitted app={a} />}
        {a.status === "approved" && <Approved />}
        {a.status === "rejected" && (
          <div className="onb-status">
            <h1>{t("onb.rejected.title")}</h1>
            <p>{t("onb.rejected.body")}</p>
            <blockquote className="note">{a.decision_reason}</blockquote>
            <p className="muted">{t("onb.rejected.help")}</p>
          </div>
        )}
        {(a.status === "draft" || a.status === "changes_requested") && <Wizard key={a.id} app={a} />}
      </main>
    </>
  );
}

function Submitted({ app }: { app: Application }) {
  const { t } = useI18n();
  return (
    <div className="onb-status">
      <div className="onb-icon" aria-hidden>⏳</div>
      <h1>{t("onb.submitted.title")}</h1>
      <p>{t("onb.submitted.body", { name: app.outlet_name })}</p>
      <ul className="onb-checks">
        {Object.entries(app.checks).map(([k, c]) => (
          <li key={k}>
            <span className={c.status === "verified" ? "ok" : "error"}>{c.status === "verified" ? "✓" : "✕"}</span>{" "}
            {t(`onb.check.${k}` as MessageKey)}
          </li>
        ))}
      </ul>
      <p className="muted">{t("onb.submitted.next")}</p>
    </div>
  );
}

function Approved() {
  const { session } = useSession();
  const { t } = useI18n();
  const router = useRouter();
  const [busy, setBusy] = useState(false);
  return (
    <div className="onb-status">
      <div className="onb-icon" aria-hidden>🎉</div>
      <h1>{t("onb.approved.title")}</h1>
      <p>{t("onb.approved.body")}</p>
      <button
        className="btn btn-primary"
        disabled={busy}
        onClick={async () => {
          setBusy(true);
          // The new owner access arrives with fresh tokens.
          await session.refresh();
          router.replace("/menu");
        }}
      >
        {busy ? t("common.wait") : t("onb.approved.open")}
      </button>
    </div>
  );
}

function Wizard({ app }: { app: Application }) {
  const { api } = useSession();
  const { t } = useI18n();
  const qc = useQueryClient();
  const [form, setForm] = useState<Form>(() => toForm(app));
  const [step, setStep] = useState<Step>(() => firstStep(app.missing) ?? "agreement");
  const [problems, setProblems] = useState<Problems>({});
  const [notice, setNotice] = useState("");

  const set = <K extends keyof Form>(k: K, v: Form[K]) => {
    setForm((f) => ({ ...f, [k]: v }));
    setProblems((p) => {
      const field = k === "lat" || k === "lng" ? "location" : k === "cost_for_two" ? "avg_cost_for_two_paise" : k;
      if (!(field in p)) return p;
      const next = { ...p };
      delete next[field];
      return next;
    });
  };

  const save = useMutation({
    mutationFn: async (input: ApplicationInput) => {
      const { data, error } = await api.catalog.PUT("/v1/partner/application", { body: input });
      if (!data) fail(error);
      return data;
    },
    onSuccess: (data) => {
      qc.setQueryData(KEY, data);
      setForm((f) => ({ ...f, bank_account_number: "", bank_account_confirm: "" }));
    },
  });

  async function persist(): Promise<boolean> {
    setNotice("");
    try {
      await save.mutateAsync(toInput(form));
      return true;
    } catch (e) {
      if (e instanceof FormProblems) {
        setProblems(e.fields);
        const s = firstStep(Object.keys(e.fields));
        if (s) setStep(s);
      } else setNotice(t("common.error"));
      return false;
    }
  }

  async function next() {
    const p = checkStep(step, form, app, true);
    if (Object.keys(p).length) {
      setProblems(p);
      return;
    }
    if (step !== "documents" && !(await persist())) return;
    setStep(STEPS[STEPS.indexOf(step) + 1] ?? step);
    window.scrollTo({ top: 0 });
  }

  async function later() {
    const p = checkStep(step, form, app, false);
    if (Object.keys(p).length) return setProblems(p);
    if (await persist()) setNotice(t("onb.saved"));
  }

  const err = (field: string) => problems[field] && <FieldError code={problems[field]} />;
  const stepDone = (s: Step) => s !== "agreement" && !app.missing.some((m) => stepOf(m) === s);

  return (
    <>
      {app.status === "changes_requested" && (
        <div className="banner banner-warn onb-banner" role="status">
          <strong>{t("onb.changes.title")}</strong> {app.decision_reason}
        </div>
      )}
      <p className="muted">{t("onb.intro")}</p>
      <nav className="stepper" aria-label={t("onb.steps")}>
        {STEPS.map((s, i) => (
          <button key={s} className="step" aria-current={s === step ? "step" : undefined} onClick={() => setStep(s)}>
            <span className="step-n">{stepDone(s) ? "✓" : i + 1}</span>
            {t(`onb.step.${s}` as MessageKey)}
          </button>
        ))}
      </nav>

      <section className="panel onb-panel">
        {step === "outlet" && (
          <>
            <h2>{t("onb.step.outlet")}</h2>
            <Field id="outlet_name" label={t("onb.f.outlet_name")} hint={t("onb.h.outlet_name")} error={err("outlet_name")}>
              <input id="outlet_name" value={form.outlet_name} maxLength={80} onChange={(e) => set("outlet_name", e.target.value)} />
            </Field>
            <Field id="contact_phone" label={t("onb.f.contact_phone")} hint={t("onb.h.contact_phone")} error={err("contact_phone")}>
              <input id="contact_phone" inputMode="tel" autoComplete="tel" value={form.contact_phone} onChange={(e) => set("contact_phone", e.target.value)} />
            </Field>
            <Field id="address" label={t("onb.f.address")} hint={t("onb.h.address")} error={err("address")}>
              <textarea id="address" rows={3} maxLength={300} value={form.address} onChange={(e) => set("address", e.target.value)} />
            </Field>
            <Field id="area" label={t("onb.f.area")} hint={t("onb.h.area")} error={err("area")}>
              <input id="area" value={form.area} maxLength={60} onChange={(e) => set("area", e.target.value)} />
            </Field>
            <div className="field">
              <label>{t("onb.f.location")}</label>
              <span className="muted hint">{t("onb.h.location")}</span>
              <PinMap lat={form.lat} lng={form.lng} label={t("onb.f.location")} onChange={(la, ln) => { set("lat", la); set("lng", ln); }} />
              <div className="row">
                <button type="button" className="btn btn-small" onClick={() => locate((la, ln) => { set("lat", la); set("lng", ln); }, () => setNotice(t("onb.locateFailed")))}>
                  {t("onb.locate")}
                </button>
                {form.lat !== null && <span className="ok">{t("onb.pinned")}</span>}
              </div>
              {err("location")}
            </div>
            <Field id="cuisines" label={t("onb.f.cuisines")} hint={t("onb.h.cuisines")} error={err("cuisines")}>
              <input id="cuisines" value={form.cuisines} placeholder={t("onb.p.cuisines")} onChange={(e) => set("cuisines", e.target.value)} />
            </Field>
            <Field id="cost" label={t("onb.f.cost")} hint={t("onb.h.cost")} error={err("avg_cost_for_two_paise")}>
              <input id="cost" inputMode="numeric" value={form.cost_for_two} onChange={(e) => set("cost_for_two", e.target.value.replace(/[^\d.]/g, ""))} />
            </Field>
            <label className="check">
              <input type="checkbox" checked={form.is_pure_veg} onChange={(e) => set("is_pure_veg", e.target.checked)} /> {t("onb.f.veg")}
            </label>
          </>
        )}

        {step === "legal" && (
          <>
            <h2>{t("onb.step.legal")}</h2>
            <Field id="fssai" label={t("onb.f.fssai")} hint={t("onb.h.fssai")} error={err("fssai_number")}>
              <input id="fssai" inputMode="numeric" maxLength={20} value={form.fssai_number} onChange={(e) => set("fssai_number", e.target.value)} />
            </Field>
            <Field id="pan" label={t("onb.f.pan")} hint={t("onb.h.pan")} error={err("pan")}>
              <input id="pan" autoCapitalize="characters" maxLength={12} value={form.pan} onChange={(e) => set("pan", e.target.value.toUpperCase())} />
            </Field>
            <Field id="legal_name" label={t("onb.f.legal_name")} hint={t("onb.h.legal_name")} error={err("legal_name")}>
              <input id="legal_name" maxLength={100} value={form.legal_name} onChange={(e) => set("legal_name", e.target.value)} />
            </Field>
            <Field id="gstin" label={t("onb.f.gstin")} hint={t("onb.h.gstin")} error={err("gstin")}>
              <input id="gstin" autoCapitalize="characters" maxLength={17} value={form.gstin} onChange={(e) => set("gstin", e.target.value.toUpperCase())} />
            </Field>
          </>
        )}

        {step === "bank" && (
          <>
            <h2>{t("onb.step.bank")}</h2>
            <p className="muted">{t("onb.bankIntro")}</p>
            <Field id="holder" label={t("onb.f.holder")} hint={t("onb.h.holder")} error={err("bank_holder_name")}>
              <input id="holder" maxLength={100} value={form.bank_holder_name} onChange={(e) => set("bank_holder_name", e.target.value)} />
            </Field>
            <Field
              id="account"
              label={t("onb.f.account")}
              hint={app.bank_account_last4 ? t("onb.h.accountSaved", { last4: app.bank_account_last4 }) : t("onb.h.account")}
              error={err("bank_account_number")}
            >
              <input id="account" inputMode="numeric" autoComplete="off" maxLength={22} value={form.bank_account_number}
                onChange={(e) => set("bank_account_number", e.target.value.replace(/\D/g, ""))} />
            </Field>
            <Field id="account2" label={t("onb.f.account2")} error={err("bank_account_confirm")}>
              <input id="account2" inputMode="numeric" autoComplete="off" maxLength={22} value={form.bank_account_confirm}
                onPaste={(e) => e.preventDefault()} onChange={(e) => set("bank_account_confirm", e.target.value.replace(/\D/g, ""))} />
            </Field>
            <Field id="ifsc" label={t("onb.f.ifsc")} hint={t("onb.h.ifsc")} error={err("bank_ifsc")}>
              <input id="ifsc" autoCapitalize="characters" maxLength={11} value={form.bank_ifsc} onChange={(e) => set("bank_ifsc", e.target.value.toUpperCase())} />
            </Field>
          </>
        )}

        {step === "documents" && <Documents app={app} gstin={form.gstin} problems={problems} setProblems={setProblems} />}

        {step === "agreement" && <Agreement app={app} onProblems={(p) => { setProblems(p); const s = firstStep(Object.keys(p)); if (s) setStep(s); }} goTo={setStep} />}

        {notice && <p className={notice === t("onb.saved") ? "ok" : "error"} role="status">{notice}</p>}
        {step !== "agreement" && (
          <div className="actions onb-actions">
            {step !== "outlet" && (
              <button className="btn" onClick={() => setStep(STEPS[STEPS.indexOf(step) - 1]!)}>{t("onb.back")}</button>
            )}
            {step !== "documents" && (
              <button className="btn" disabled={save.isPending} onClick={() => void later()}>{t("onb.later")}</button>
            )}
            <button className="btn btn-primary" disabled={save.isPending} onClick={() => void next()}>
              {save.isPending ? t("common.wait") : t("onb.next")}
            </button>
          </div>
        )}
      </section>
    </>
  );
}

function locate(ok: (lat: number, lng: number) => void, failed: () => void) {
  if (!navigator.geolocation) return failed();
  navigator.geolocation.getCurrentPosition(
    (p) => ok(Math.round(p.coords.latitude * 1e6) / 1e6, Math.round(p.coords.longitude * 1e6) / 1e6),
    failed,
    { enableHighAccuracy: true, timeout: 10000 },
  );
}

function Field({ id, label, hint, error, children }: { id: string; label: string; hint?: string; error?: ReactNode; children: ReactNode }) {
  return (
    <div className="field">
      <label htmlFor={id}>{label}</label>
      {children}
      {hint && <span className="muted hint">{hint}</span>}
      {error}
    </div>
  );
}

function FieldError({ code }: { code: string }) {
  const { t } = useI18n();
  return (
    <span className="error" role="alert">
      {t(`onb.err.${code}` as MessageKey)}
    </span>
  );
}

const sizeText = (n: number) => (n > 1024 * 1024 ? `${(n / 1024 / 1024).toFixed(1)} MB` : `${Math.max(1, Math.round(n / 1024))} KB`);

function Documents({ app, gstin, problems, setProblems }: { app: Application; gstin: string; problems: Problems; setProblems: (p: Problems) => void }) {
  const { api } = useSession();
  const { t } = useI18n();
  const qc = useQueryClient();
  const [busy, setBusy] = useState<DocKind | null>(null);
  const needed = requiredDocs(gstin);

  async function upload(kind: DocKind, file: File) {
    const field = `doc_${kind}`;
    if (file.size > MAX_DOC_BYTES) return setProblems({ ...problems, [field]: "size" });
    if (!DOC_TYPES.includes(file.type)) return setProblems({ ...problems, [field]: "type" });
    setBusy(kind);
    try {
      const res = await api.raw("catalog", `/v1/partner/application/documents/${kind}?name=${encodeURIComponent(file.name)}`, {
        method: "PUT",
        body: file,
        headers: { "Content-Type": file.type || "application/octet-stream" },
      });
      const body = (await res.json()) as Application & { error?: { fields?: Problems } };
      if (!res.ok) return setProblems({ ...problems, [field]: body.error?.fields?.[field] ?? "upload" });
      qc.setQueryData(KEY, body);
      const next = { ...problems };
      delete next[field];
      setProblems(next);
    } catch {
      setProblems({ ...problems, [field]: "upload" });
    } finally {
      setBusy(null);
    }
  }

  async function view(kind: DocKind) {
    // Open the tab first so the browser doesn't block it as a pop-up.
    const tab = window.open("", "_blank");
    const res = await api.raw("catalog", `/v1/partner/application/documents/${kind}`);
    if (!res.ok || !tab) return tab?.close();
    tab.location.href = URL.createObjectURL(await res.blob());
  }

  return (
    <>
      <h2>{t("onb.step.documents")}</h2>
      <p className="muted">{t("onb.docsIntro")}</p>
      <ul className="docs">
        {DOC_KINDS.map((kind) => {
          const doc = app.documents[kind];
          const required = needed.includes(kind);
          if (kind === "gst_certificate" && !required && !doc) return null;
          return (
            <li key={kind} className={`doc${doc ? " done" : ""}`}>
              <div className="doc-text">
                <strong>
                  {t(`onb.doc.${kind}` as MessageKey)} {!required && <span className="muted">({t("onb.optional")})</span>}
                </strong>
                <span className="muted">{t(`onb.docHint.${kind}` as MessageKey)}</span>
                {doc && (
                  <span className="ok">
                    ✓ {doc.name || t("onb.uploaded")} · {sizeText(doc.size)}
                  </span>
                )}
                {problems[`doc_${kind}`] && <FieldError code={problems[`doc_${kind}`]!} />}
              </div>
              <div className="actions">
                {doc && (
                  <button type="button" className="btn btn-small" onClick={() => void view(kind)}>
                    {t("onb.view")}
                  </button>
                )}
                <label className={`btn btn-small${doc ? "" : " btn-primary"}`} aria-disabled={busy !== null}>
                  {busy === kind ? t("onb.uploading") : doc ? t("onb.replace") : t("onb.upload")}
                  <input
                    type="file"
                    className="sr-only"
                    accept={DOC_TYPES.join(",")}
                    disabled={busy !== null}
                    onChange={(e) => {
                      const f = e.target.files?.[0];
                      e.target.value = "";
                      if (f) void upload(kind, f);
                    }}
                  />
                </label>
              </div>
            </li>
          );
        })}
      </ul>
    </>
  );
}

function Agreement({ app, onProblems, goTo }: { app: Application; onProblems: (p: Problems) => void; goTo: (s: Step) => void }) {
  const { api } = useSession();
  const { t } = useI18n();
  const qc = useQueryClient();
  const [agreed, setAgreed] = useState(false);
  const [error, setError] = useState("");
  const contract = useQuery({
    queryKey: ["contract"],
    queryFn: async () => {
      const { data } = await api.catalog.GET("/v1/partner/contract");
      if (!data) throw new Error("no contract");
      return data;
    },
    staleTime: Infinity,
  });
  const submit = useMutation({
    mutationFn: async (version: string) => {
      const { data, error: e } = await api.catalog.POST("/v1/partner/application/submit", { body: { contract_version: version } });
      if (!data) fail(e);
      return data;
    },
    onSuccess: (data) => qc.setQueryData(KEY, data),
    onError: (e) => {
      if (e instanceof FormProblems) {
        setError(t("onb.fixFirst"));
        onProblems(e.fields);
      } else setError(t("common.error"));
    },
  });
  const missing = app.missing.filter((m) => m !== "contract");
  const pct = contract.data ? contract.data.commission_bps / 100 : null;

  return (
    <>
      <h2>{t("onb.step.agreement")}</h2>
      {missing.length > 0 && (
        <div className="note" role="status">
          <strong>{t("onb.stillNeeded")}</strong>
          <ul>
            {missing.map((m) => (
              <li key={m}>
                <button type="button" className="link" onClick={() => goTo(stepOf(m))}>
                  {t(`onb.need.${m}` as MessageKey)}
                </button>
              </li>
            ))}
          </ul>
        </div>
      )}
      {pct !== null && <p className="onb-commission">{t("onb.commission", { pct })}</p>}
      <pre className="contract" tabIndex={0}>{contract.data?.text ?? t("common.wait")}</pre>
      <label className="check">
        <input type="checkbox" checked={agreed} onChange={(e) => setAgreed(e.target.checked)} /> {t("onb.agree")}
      </label>
      {error && <p className="error" role="alert">{error}</p>}
      <div className="actions onb-actions">
        <button className="btn" onClick={() => goTo("documents")}>{t("onb.back")}</button>
        <button
          className="btn btn-primary"
          disabled={!agreed || !contract.data || submit.isPending || missing.length > 0}
          onClick={() => {
            setError("");
            submit.mutate(contract.data!.version);
          }}
        >
          {submit.isPending ? t("onb.checking") : t("onb.submit")}
        </button>
      </div>
    </>
  );
}
