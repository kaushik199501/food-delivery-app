"use client";

import { errorKey } from "@fd/customer-core/errors";
import { ageOn, cleanPhone, formatPhone, isValidPhone, MIN_AGE, toISODate } from "@fd/customer-core/validation";
import { useRouter } from "next/navigation";
import { useEffect, useRef, useState, type FormEvent } from "react";

import { useI18n } from "@/lib/i18n";
import { useSession } from "@/lib/session";

import { Button, Field, Spinner } from "./ui";

const RESEND_SECONDS = 30;

/** Mobile number, then the SMS code, then (first time only) name and date of birth. */
export function Login({ next }: { next: string }) {
  const { t } = useI18n();
  const { session, ready, signedIn } = useSession();
  const router = useRouter();
  const [step, setStep] = useState<"phone" | "code" | "signup">("phone");
  const [phone, setPhone] = useState("");
  const [code, setCode] = useState("");
  const [token, setToken] = useState("");
  const [name, setName] = useState("");
  const [dob, setDob] = useState("");
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const [wait, setWait] = useState(0);
  const codeBox = useRef<HTMLInputElement>(null);

  useEffect(() => {
    if (signedIn) router.replace(next);
  }, [signedIn, next, router]);
  useEffect(() => {
    if (wait <= 0) return;
    const id = setTimeout(() => setWait((w) => w - 1), 1000);
    return () => clearTimeout(id);
  }, [wait]);

  /** Runs one login step; a failure shows its message, a dead connection says so. */
  async function run(fn: () => Promise<void>) {
    setBusy(true);
    setError(null);
    try {
      await fn();
    } catch {
      setError(t("common.offline"));
    } finally {
      setBusy(false);
    }
  }
  const say = (c: string) => setError(t(errorKey({ error: { code: c } })));

  const askCode = () =>
    run(async () => {
      const r = await session.action("otp-request", { phone });
      // "resend_too_soon" means a code is already on its way: go on to it.
      if (r.ok || r.code === "resend_too_soon") {
        setStep("code");
        setWait(RESEND_SECONDS);
      } else say(r.code);
    });

  const verify = (value: string) =>
    run(async () => {
      const r = await session.action("otp-verify", { phone, code: value });
      if (!r.ok) {
        say(r.code);
        setCode("");
        codeBox.current?.focus();
      } else if (r.result.status === "signup_required" && r.result.signup_token) {
        setToken(r.result.signup_token);
        setStep("signup");
      }
    });

  const born = dob ? new Date(`${dob}T00:00:00`) : null;
  const young = !!born && ageOn(born, new Date()) < MIN_AGE;
  const signUp = () =>
    run(async () => {
      const r = await session.action("signup", { signup_token: token, full_name: name.trim(), date_of_birth: toISODate(born!) });
      if (!r.ok) say(r.code);
    });

  function submit(e: FormEvent) {
    e.preventDefault();
    if (step === "phone") {
      if (isValidPhone(phone)) void askCode();
      else setError(t("auth.phone.invalid"));
    } else if (step === "code") {
      if (code.length === 6) void verify(code);
    } else void signUp();
  }

  if (!ready || signedIn) return <Spinner />;
  return (
    <div className="wrap page" style={{ maxWidth: 480 }}>
      {step === "phone" ? (
        <form className="stack" onSubmit={submit}>
          <h1>{t("auth.phone.title")}</h1>
          <Field
            label={t("web.mobile")}
            hint={t("auth.phone.hint")}
            type="tel"
            inputMode="numeric"
            autoComplete="tel-national"
            autoFocus
            maxLength={16}
            value={formatPhone(phone)}
            error={error}
            onChange={(e) => {
              setPhone(cleanPhone(e.target.value));
              setError(null);
            }}
          />
          <Button type="submit" busy={busy}>
            {t("common.continue")}
          </Button>
          <p className="muted small">{t("auth.signup.terms")}</p>
        </form>
      ) : step === "code" ? (
        <form className="stack" onSubmit={submit}>
          <h1>{t("auth.otp.title", { phone: `+91 ${formatPhone(phone)}` })}</h1>
          <Field
            ref={codeBox}
            label={t("web.code")}
            inputMode="numeric"
            autoComplete="one-time-code"
            autoFocus
            maxLength={6}
            value={code}
            error={error}
            style={{ fontSize: "1.6rem", letterSpacing: "0.35em", fontWeight: 600 }}
            onChange={(e) => {
              const v = e.target.value.replace(/\D/g, "").slice(0, 6);
              setCode(v);
              setError(null);
              if (v.length === 6 && !busy) void verify(v);
            }}
          />
          <Button type="submit" busy={busy} disabled={code.length !== 6}>
            {t("common.continue")}
          </Button>
          <div className="between">
            {wait > 0 ? (
              <span className="muted">{t("auth.otp.resendIn", { seconds: wait })}</span>
            ) : (
              <Button kind="link" onClick={() => void askCode()}>
                {t("auth.otp.resend")}
              </Button>
            )}
            <Button
              kind="link"
              onClick={() => {
                setStep("phone");
                setCode("");
                setError(null);
              }}
            >
              {t("auth.otp.changeNumber")}
            </Button>
          </div>
        </form>
      ) : (
        <form className="stack" onSubmit={submit}>
          <h1>{t("auth.signup.title")}</h1>
          <Field label={t("auth.signup.name")} placeholder={t("auth.signup.namePlaceholder")} autoComplete="name" autoFocus maxLength={80} value={name} onChange={(e) => setName(e.target.value)} />
          <Field label={t("auth.signup.dob")} type="date" autoComplete="bday" min="1900-01-01" value={dob} error={young ? t("auth.signup.underage") : error} onChange={(e) => setDob(e.target.value)} />
          <Button type="submit" busy={busy} disabled={!name.trim() || !born || young}>
            {t("common.continue")}
          </Button>
          <p className="muted small">{t("auth.signup.terms")}</p>
        </form>
      )}
    </div>
  );
}
