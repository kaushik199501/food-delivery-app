"use client";

import { useQueries, useQuery } from "@tanstack/react-query";
import { useRouter } from "next/navigation";
import { useState, useSyncExternalStore, type FormEvent } from "react";

import { LanguagePicker } from "@/components/LanguagePicker";
import { useI18n } from "@/lib/i18n";
import { fetchRestaurantPage } from "@/lib/restaurantPage";
import { useSession } from "@/lib/session";
import { ROLE_LABEL } from "@/lib/team";

const SHOWN = 3;

function onHash(cb: () => void) {
  window.addEventListener("hashchange", cb);
  return () => window.removeEventListener("hashchange", cb);
}

/** Opened from the link an owner sends (#44): joins one login to their outlets. */
export default function InvitePage() {
  const { api, session, tokens } = useSession();
  const { t } = useI18n();
  const router = useRouter();
  // null while rendering on the server, where the part after "#" is unknown.
  const token = useSyncExternalStore(
    onHash,
    () => window.location.hash.slice(1),
    () => null,
  );
  const [name, setName] = useState("");
  const [dob, setDob] = useState("");
  const [password, setPassword] = useState("");
  const [error, setError] = useState("");
  const [busy, setBusy] = useState(false);

  const look = useQuery({
    queryKey: ["invite", token],
    queryFn: async () => {
      const { data, error: e, response } = await api.identity.POST("/v1/auth/invites/look", { body: { token: token ?? "" } });
      if (response.status === 404) return "gone" as const;
      if (e) throw new Error(response.status === 429 ? "tooMany" : "failed");
      return data;
    },
    enabled: token !== null,
    retry: false,
    staleTime: Infinity,
  });
  const invite = look.data === "gone" ? undefined : look.data;
  const ids = invite?.restaurant_ids ?? [];
  const pages = useQueries({
    queries: ids.slice(0, SHOWN).map((id) => ({ queryKey: ["restaurant", id], queryFn: () => fetchRestaurantPage(api, id) })),
  });
  const names = pages.flatMap((p) => p.data?.restaurant.name ?? []).join(", ") || t("rest.invite.yourOutlet");
  const places = ids.length > SHOWN ? t("rest.invite.more", { places: names, count: ids.length - SHOWN }) : names;

  async function submit(e: FormEvent) {
    e.preventDefault();
    if (!invite || !token) return;
    setBusy(true);
    setError("");
    const { error: bad, response } = await api.identity
      .POST("/v1/auth/invites/accept", {
        body: invite.has_account ? { token, password } : { token, password, full_name: name.trim(), date_of_birth: dob },
      })
      .catch(() => ({ error: { error: { code: "network" } }, response: undefined }));
    if (bad) {
      setBusy(false);
      const code = bad.error.code;
      if (code === "invite_gone") return void look.refetch();
      if (code === "invite_password") return setError(t("rest.invite.badPassword"));
      if (code === "underage") return setError(t("rest.invite.underage"));
      if (response?.status === 429) return setError(t("rest.invite.tooMany"));
      if (response?.status === 400) return setError(t("join.err.check"));
      return setError(t("common.error"));
    }
    // Already logged in with this email: fresh tokens carry the new outlet.
    if (tokens && tokens.user.email?.toLowerCase() === invite.email.toLowerCase()) {
      await session.refresh();
      return router.replace("/");
    }
    if (tokens) await session.logout();
    router.replace(`/login?joined=1&email=${encodeURIComponent(invite.email)}`);
  }

  const fresh = invite && !invite.has_account;
  const ready = invite && password && (!fresh || (name.trim() && dob && password.length >= 12));

  return (
    <main className="login">
      <div style={{ display: "flex", justifyContent: "flex-end" }}>
        <LanguagePicker />
      </div>
      {token === "" || look.data === "gone" ? (
        <>
          <h1>{t("rest.invite.gone")}</h1>
          <p className="muted">{t("rest.invite.goneBody")}</p>
        </>
      ) : look.isError ? (
        <>
          <p className="error" role="alert">
            {t(look.error.message === "tooMany" ? "rest.invite.tooMany" : "common.error")}
          </p>
          <button className="btn" onClick={() => void look.refetch()}>
            {t("common.retry")}
          </button>
        </>
      ) : !invite ? (
        <p className="muted">{t("common.wait")}</p>
      ) : (
        <>
          <h1>{t("rest.invite.title")}</h1>
          <p>{t("rest.invite.body", { name: invite.inviter, places })}</p>
          <p className="note">
            <strong>{t(ROLE_LABEL[invite.role])}</strong>
            <br />
            {t(invite.role === "restaurant_manager" ? "rest.role.managerCan" : "rest.role.kitchenCan")}
          </p>
          {!fresh && <p>{t("rest.invite.haveLogin")}</p>}
          <form onSubmit={submit} noValidate>
            <div className="field">
              <label htmlFor="email">{t("staff.login.email")}</label>
              <input id="email" type="email" autoComplete="username" value={invite.email} readOnly />
            </div>
            {fresh && (
              <>
                <div className="field">
                  <label htmlFor="name">{t("join.name")}</label>
                  <input id="name" autoComplete="name" value={name} maxLength={80} onChange={(e) => setName(e.target.value)} />
                </div>
                <div className="field">
                  <label htmlFor="dob">{t("join.dob")}</label>
                  <input id="dob" type="date" autoComplete="bday" value={dob} max={new Date().toISOString().slice(0, 10)} onChange={(e) => setDob(e.target.value)} />
                  <span className="muted hint">{t("join.dobHint")}</span>
                </div>
              </>
            )}
            <div className="field">
              <label htmlFor="password">{t(fresh ? "join.password" : "staff.login.password")}</label>
              <input
                id="password"
                type="password"
                autoComplete={fresh ? "new-password" : "current-password"}
                value={password}
                maxLength={128}
                onChange={(e) => {
                  setPassword(e.target.value);
                  setError("");
                }}
              />
              {fresh && <span className="muted hint">{t("join.passwordHint")}</span>}
            </div>
            {error && (
              <p className="error" role="alert">
                {error}
              </p>
            )}
            <button className="btn btn-primary" style={{ width: "100%" }} disabled={busy || !ready}>
              {busy ? t("common.wait") : t("rest.invite.join")}
            </button>
          </form>
        </>
      )}
    </main>
  );
}
