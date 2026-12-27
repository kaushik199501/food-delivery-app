"use client";

import Link from "next/link";
import { useRouter } from "next/navigation";
import { useState, type FormEvent } from "react";

import { LanguagePicker } from "@/components/LanguagePicker";
import { useI18n } from "@/lib/i18n";
import { useSession } from "@/lib/session";

/** A new restaurant partner creates their login. The form itself comes after. */
export default function JoinPage() {
  const { session } = useSession();
  const { t } = useI18n();
  const router = useRouter();
  const [name, setName] = useState("");
  const [email, setEmail] = useState("");
  const [dob, setDob] = useState("");
  const [password, setPassword] = useState("");
  const [show, setShow] = useState(false);
  const [error, setError] = useState("");
  const [busy, setBusy] = useState(false);

  const tooShort = password.length > 0 && password.length < 12;

  async function submit(e: FormEvent) {
    e.preventDefault();
    setBusy(true);
    setError("");
    const r = await session.action("partner-signup", { full_name: name.trim(), email: email.trim(), date_of_birth: dob, password });
    setBusy(false);
    if (r.ok) return router.replace(`/login?joined=1&email=${encodeURIComponent(email.trim())}`);
    if (r.code === "email_taken") return setError(t("join.err.taken"));
    if (r.code === "underage") return setError(t("join.err.underage"));
    if (r.status === 429) return setError(t("join.err.tooMany"));
    if (r.status === 400) return setError(t("join.err.check"));
    setError(t("common.error"));
  }

  return (
    <main className="login">
      <div style={{ display: "flex", justifyContent: "flex-end" }}>
        <LanguagePicker />
      </div>
      <h1>{t("join.title")}</h1>
      <p className="muted">{t("join.intro")}</p>
      <ol className="join-steps">
        <li>{t("join.step1")}</li>
        <li>{t("join.step2")}</li>
        <li>{t("join.step3")}</li>
      </ol>
      <form onSubmit={submit} noValidate>
        <div className="field">
          <label htmlFor="name">{t("join.name")}</label>
          <input id="name" autoComplete="name" value={name} maxLength={80} onChange={(e) => setName(e.target.value)} autoFocus />
        </div>
        <div className="field">
          <label htmlFor="email">{t("staff.login.email")}</label>
          <input id="email" type="email" autoComplete="email" value={email} onChange={(e) => setEmail(e.target.value)} />
        </div>
        <div className="field">
          <label htmlFor="dob">{t("join.dob")}</label>
          <input id="dob" type="date" autoComplete="bday" value={dob} max={new Date().toISOString().slice(0, 10)} onChange={(e) => setDob(e.target.value)} />
          <span className="muted hint">{t("join.dobHint")}</span>
        </div>
        <div className="field">
          <label htmlFor="password">{t("join.password")}</label>
          <div className="row">
            <input id="password" type={show ? "text" : "password"} autoComplete="new-password" value={password} maxLength={128}
              onChange={(e) => setPassword(e.target.value)} aria-describedby="pw-hint" style={{ flex: 1 }} />
            <button type="button" className="btn btn-small" onClick={() => setShow(!show)} aria-pressed={show}>
              {show ? t("join.hide") : t("join.show")}
            </button>
          </div>
          <span id="pw-hint" className={tooShort ? "error hint" : "muted hint"}>{t("join.passwordHint")}</span>
        </div>
        {error && <p className="error" role="alert">{error}</p>}
        <button className="btn btn-primary" style={{ width: "100%" }} disabled={busy || !name.trim() || !email.trim() || !dob || password.length < 12}>
          {busy ? t("common.wait") : t("join.create")}
        </button>
      </form>
      <p className="muted" style={{ textAlign: "center", marginTop: 16 }}>
        {t("join.haveAccount")} <Link href="/login">{t("join.login")}</Link>
      </p>
    </main>
  );
}
