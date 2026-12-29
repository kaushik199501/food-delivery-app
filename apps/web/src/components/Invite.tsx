"use client";

import type { Referral } from "@fd/api-client";
import { errorKey } from "@fd/customer-core/errors";
import { friendKey, inviteText, inviteVars } from "@fd/customer-core/rewards";
import { useQuery, useQueryClient } from "@tanstack/react-query";
import Link from "next/link";
import { type FormEvent, useState } from "react";

import { useI18n } from "@/lib/i18n";
import { type ApiFailure, fail } from "@/lib/place";
import { mine, useSession } from "@/lib/session";
import { useShare } from "@/lib/share";
import { loginPath } from "@/lib/urls";

import { Account } from "./Account";
import { Button, Field, Retry, Spinner } from "./ui";

const KEY = ["referral"];

export function Invite() {
  const { t } = useI18n();
  return (
    <Account title={t("invite.title")}>
      <Mine />
    </Account>
  );
}

function useReferral(enabled = true) {
  const { api } = useSession();
  return useQuery({
    queryKey: KEY,
    meta: mine,
    enabled,
    queryFn: async () => {
      const { data, error } = await api.orders.GET("/v1/referral");
      if (!data) fail(error);
      return data;
    },
  });
}

/** The customer's code, what it earned, and who used it. */
function Mine() {
  const { t, locale, money, date } = useI18n();
  const { share, copied } = useShare();
  const ref = useReferral();
  if (ref.isError && !ref.data) return <Retry onRetry={() => void ref.refetch()} />;
  if (!ref.data) return <Spinner />;
  const r = ref.data;
  const vars = inviteVars(locale, r.rules);
  return (
    <div className="stack-lg">
      {r.rules.enabled ? (
        <section className="panel">
          <h2>{t("invite.headline", vars)}</h2>
          <p>{t("invite.how", vars)}</p>
          <div>
            <p className="muted">{t("invite.yourCode")}</p>
            <strong className="code">{r.code}</strong>
          </div>
          <div className="row">
            <Button onClick={() => void share(inviteText(t, locale, r))}>{t("invite.share")}</Button>
            {copied ? <span role="status">{t("invite.copied")}</span> : null}
          </div>
          <p className="muted small">{t("invite.rules", vars)}</p>
        </section>
      ) : (
        <section className="panel">
          <h2>{t("invite.offTitle")}</h2>
          <p>{t("invite.off")}</p>
        </section>
      )}
      <Claim r={r} />
      {r.can_use_code ? <UseCode /> : null}
      {r.friends.length ? (
        <section className="stack">
          <div>
            <p className="muted">{t("invite.earned")}</p>
            <strong style={{ font: "800 2.4rem/1 var(--display)" }}>{money(r.earned_paise)}</strong>
            <p className="muted">{t("invite.month", { count: r.this_month, limit: r.rules.monthly_limit })}</p>
          </div>
          <h2>{t("invite.friends")}</h2>
          <ul className="rows">
            {r.friends.map((f) => (
              <li key={f.joined_at} className="between" style={{ paddingBlock: 12 }}>
                <div>
                  <p>{t(friendKey(f))}</p>
                  <p className="muted small">{t("invite.joined", { date: date(f.joined_at, { day: "numeric", month: "long" }) })}</p>
                </div>
                {f.status === "rewarded" && f.reward_paise ? <strong className="good">+{money(f.reward_paise)}</strong> : null}
              </li>
            ))}
          </ul>
        </section>
      ) : null}
    </div>
  );
}

/** How the invite this customer used stands. */
function Claim({ r }: { r: Referral }) {
  const { t, money, date } = useI18n();
  const c = r.claim;
  if (!c) return null;
  return (
    <p className={`notice${c.status === "rewarded" ? " good-box" : ""}`}>
      {t(`invite.claim.${c.status}`, {
        amount: money(c.reward_paise),
        min: money(c.min_order_paise),
        date: date(c.expires_at, { day: "numeric", month: "long" }),
      })}
    </p>
  );
}

function useClaim() {
  const { t } = useI18n();
  const { api } = useSession();
  const qc = useQueryClient();
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<string | null>(null);
  async function claim(code: string) {
    setBusy(true);
    setError(null);
    try {
      const { data, error: e } = await api.orders.POST("/v1/referral/use", { body: { code } });
      if (data) qc.setQueryData(KEY, data);
      else setError(t(errorKey(e)));
    } catch {
      setError(t("common.offline"));
    }
    setBusy(false);
  }
  return { busy, error, claim };
}

function UseCode() {
  const { t } = useI18n();
  const [code, setCode] = useState("");
  const { busy, error, claim } = useClaim();
  return (
    <form
      className="stack"
      style={{ maxWidth: 420 }}
      onSubmit={(e: FormEvent) => {
        e.preventDefault();
        if (code.trim()) void claim(code);
      }}
    >
      <h2>{t("invite.haveCode")}</h2>
      <Field label={t("invite.codeLabel")} value={code} maxLength={12} autoComplete="off" autoCapitalize="characters" error={error} onChange={(e) => setCode(e.target.value)} />
      <div>
        <Button type="submit" kind="plain" busy={busy} disabled={!code.trim()}>
          {t("invite.use")}
        </Button>
      </div>
    </form>
  );
}

/** The page behind an invite link: what the code gives, then one press to take it. */
export function InviteLanding({ code }: { code: string }) {
  const { t, locale } = useI18n();
  const { api, ready, signedIn } = useSession();
  const { busy, error, claim } = useClaim();
  const offer = useQuery({
    queryKey: ["invite-offer", code],
    retry: false,
    queryFn: async () => {
      const { data, error: e } = await api.orders.GET("/v1/referral/offers/{code}", { params: { path: { code } } });
      if (!data) fail(e);
      return data;
    },
  });
  const me = useReferral(signedIn);
  if (offer.isError) {
    return (
      <div className="wrap narrow page stack">
        <h1>{t("invite.title")}</h1>
        <p className="notice bad-box">{t(errorKey((offer.error as ApiFailure).body))}</p>
        <div>
          <Link className="btn" href="/">
            {t("invite.order")}
          </Link>
        </div>
      </div>
    );
  }
  if (!offer.data || !ready || (signedIn && !me.data && !me.isError)) return <Spinner />;
  const vars = inviteVars(locale, offer.data);
  const claimed = me.data?.claim;
  const own = me.data?.code === code.toUpperCase();
  const canUse = !!me.data?.can_use_code && !own && !claimed;
  return (
    <div className="wrap narrow page stack">
      <h1>{t(claimed ? "invite.accepted" : "invite.landing", vars)}</h1>
      {claimed && me.data ? <Claim r={me.data} /> : <p>{t("invite.landingBody", vars)}</p>}
      {error || (signedIn && me.data && !claimed && !canUse) ? (
        <p className="notice bad-box" role="alert">
          {error ?? t(own ? "invite.err.self" : "invite.err.notNew")}
        </p>
      ) : null}
      <div className="row">
        {!signedIn ? (
          <Link className="btn" href={loginPath(`/r/${encodeURIComponent(code)}`)}>
            {t("invite.accept")}
          </Link>
        ) : !canUse ? (
          <Link className="btn" href="/">
            {t("invite.order")}
          </Link>
        ) : (
          <Button busy={busy} onClick={() => void claim(code)}>
            {t("invite.use")}
          </Button>
        )}
      </div>
    </div>
  );
}
