"use client";

import Link from "next/link";
import { useRouter } from "next/navigation";
import QRCode from "qrcode";
import { useEffect, useState, useSyncExternalStore, type FormEvent } from "react";

import { LanguagePicker } from "@/components/LanguagePicker";
import { useI18n } from "@/lib/i18n";
import { useSession } from "@/lib/session";

const noSubscribe = () => () => {};

type Step = { kind: "password" } | { kind: "code"; mfa: string } | { kind: "setup"; mfa: string; secret: string; qr: string };

export default function LoginPage() {
  const { session, tokens, ready } = useSession();
  const { t } = useI18n();
  const router = useRouter();
  const [step, setStep] = useState<Step>({ kind: "password" });
  // Coming from sign-up: ?joined=1&email=…
  const search = useSyncExternalStore(noSubscribe, () => window.location.search, () => "");
  const params = new URLSearchParams(search);
  const joined = params.get("joined") === "1";
  const [typedEmail, setEmail] = useState<string | null>(null);
  const email = typedEmail ?? params.get("email") ?? "";
  const [password, setPassword] = useState("");
  const [code, setCode] = useState("");
  const [error, setError] = useState("");
  const [busy, setBusy] = useState(false);

  useEffect(() => {
    if (ready && tokens) router.replace("/");
  }, [ready, tokens, router]);

  function explain(status: number, codeName: string): string {
    if (status === 429 || codeName === "locked") return t("staff.login.locked");
    if (status === 403) return t("staff.login.notRestaurant");
    if (codeName === "invalid_code" || codeName === "wrong_code") return t("staff.login.wrongCode");
    if (status === 401) return step.kind === "password" ? t("staff.login.wrongPassword") : t("staff.login.wrongCode");
    return t("common.error");
  }

  async function submitPassword(e: FormEvent) {
    e.preventDefault();
    setBusy(true);
    setError("");
    const r = await session.action("login", { email: email.trim(), password });
    setBusy(false);
    if (!r.ok) return setError(explain(r.status, r.code));
    const { status, mfa_token: mfa = "" } = r.result;
    if (status === "totp_required") return setStep({ kind: "code", mfa });
    if (status === "totp_setup_required") {
      const s = await session.action("totp-setup", { mfa_token: mfa });
      if (!s.ok || !s.result.otpauth_url) return setError(t("common.error"));
      const qr = await QRCode.toDataURL(s.result.otpauth_url, { margin: 1, width: 400 });
      return setStep({ kind: "setup", mfa, secret: s.result.secret ?? "", qr });
    }
  }

  async function submitCode(e: FormEvent) {
    e.preventDefault();
    if (step.kind === "password") return;
    setBusy(true);
    setError("");
    const r = await session.action(step.kind === "setup" ? "totp-confirm" : "totp-verify", { mfa_token: step.mfa, code: code.trim() });
    setBusy(false);
    if (!r.ok) {
      setCode("");
      return setError(explain(r.status, r.code));
    }
    if (r.result.status === "ok") router.replace("/");
  }

  return (
    <main className="login">
      <div style={{ display: "flex", justifyContent: "flex-end" }}>
        <LanguagePicker />
      </div>
      <h1>{t("staff.login.title")}</h1>

      {step.kind === "password" && (
        <form onSubmit={submitPassword} noValidate>
          {joined ? <p className="ok" role="status">{t("join.created")}</p> : <p className="muted">{t("staff.login.hint")}</p>}
          <div className="field">
            <label htmlFor="email">{t("staff.login.email")}</label>
            <input id="email" type="email" autoComplete="username" required value={email} onChange={(e) => setEmail(e.target.value)} autoFocus />
          </div>
          <div className="field">
            <label htmlFor="password">{t("staff.login.password")}</label>
            <input id="password" type="password" autoComplete="current-password" required value={password} onChange={(e) => setPassword(e.target.value)} />
          </div>
          {error && <p className="error" role="alert">{error}</p>}
          <button className="btn btn-primary" style={{ width: "100%" }} disabled={busy || !email || !password}>
            {busy ? t("common.wait") : t("common.continue")}
          </button>
          <p className="muted" style={{ textAlign: "center", marginTop: 16 }}>
            {t("join.new")} <Link href="/join">{t("join.cta")}</Link>
          </p>
        </form>
      )}

      {step.kind !== "password" && (
        <form onSubmit={submitCode} noValidate>
          {step.kind === "setup" ? (
            <>
              <p>{t("staff.login.setupIntro")}</p>
              <img className="qr" src={step.qr} alt={t("staff.login.qrAlt")} />
              <p className="muted">{t("staff.login.setupManual")}</p>
              <p className="secret">{step.secret}</p>
            </>
          ) : (
            <p>{t("staff.login.codeIntro")}</p>
          )}
          <div className="field">
            <label htmlFor="code">{t("staff.login.code")}</label>
            <input
              id="code"
              inputMode="numeric"
              autoComplete="one-time-code"
              maxLength={6}
              value={code}
              onChange={(e) => setCode(e.target.value.replace(/\D/g, ""))}
              autoFocus
            />
          </div>
          {error && <p className="error" role="alert">{error}</p>}
          <button className="btn btn-primary" style={{ width: "100%" }} disabled={busy || code.length !== 6}>
            {busy ? t("common.wait") : t("staff.login.verify")}
          </button>
          <button
            type="button"
            className="btn"
            style={{ width: "100%", marginTop: 8 }}
            onClick={() => {
              setStep({ kind: "password" });
              setCode("");
              setError("");
            }}
          >
            {t("staff.login.back")}
          </button>
        </form>
      )}
    </main>
  );
}
