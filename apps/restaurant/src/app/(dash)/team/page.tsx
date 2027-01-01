"use client";

import type { TeamMember, TeamRole, TeamRoleName } from "@fd/api-client";
import type { MessageKey } from "@fd/i18n";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { useRouter } from "next/navigation";
import { useState, type FormEvent } from "react";

import { useI18n } from "@/lib/i18n";
import { useRestaurant, type Outlet } from "@/lib/restaurant";
import { useSession } from "@/lib/session";
import { inviteLink, ROLE_LABEL, setRole, TEAM_ROLES, type Team } from "@/lib/team";

const KEY = ["team"];

/** Who works here (#44): owners invite managers and kitchen staff, and add outlets. */
export default function TeamPage() {
  const { api, tokens } = useSession();
  const { t, locale } = useI18n();
  const qc = useQueryClient();
  const outlets = useRestaurant().outlets.filter((o) => o.isOwner);
  const team = useQuery({
    queryKey: KEY,
    queryFn: async () => {
      const { data, error } = await api.identity.GET("/v1/team");
      if (error) throw new Error(error.error.message);
      return data;
    },
  });

  /** Show the change now; put the old list back if the server refuses. */
  function optimistic<V>(apply: (old: Team, v: V) => Team, call: (v: V) => Promise<{ error?: unknown }>) {
    return {
      mutationFn: async (v: V) => {
        const { error } = await call(v);
        if (error) throw new Error("team");
      },
      onMutate: async (v: V) => {
        await qc.cancelQueries({ queryKey: KEY });
        const before = qc.getQueryData<Team>(KEY);
        qc.setQueryData<Team>(KEY, (old) => (old ? apply(old, v) : old));
        return { before };
      },
      onError: (_e: Error, _v: V, c?: { before?: Team }) => qc.setQueryData(KEY, c?.before),
      onSettled: () => qc.invalidateQueries({ queryKey: KEY }),
    };
  }
  const change = useMutation(
    optimistic(
      (old: Team, v: { id: string; roles: TeamRole[] }) => ({
        ...old,
        members: v.roles.length ? old.members.map((m) => (m.id === v.id ? { ...m, roles: v.roles } : m)) : old.members.filter((m) => m.id !== v.id),
      }),
      (v) =>
        api.identity.PUT("/v1/team/{id}", {
          params: { path: { id: v.id } },
          body: { roles: v.roles },
        }),
    ),
  );
  const cancel = useMutation(
    optimistic(
      (old: Team, id: string) => ({ ...old, invites: old.invites.filter((i) => i.id !== id) }),
      (id) => api.identity.DELETE("/v1/team/invites/{id}", { params: { path: { id } } }),
    ),
  );

  const nameOf = (id: string) => outlets.find((o) => o.id === id)?.name || "…";
  const others = team.data?.members.filter((m) => m.id !== tokens?.user.id) ?? [];

  return (
    <main className="page">
      <h1 style={{ marginTop: 0 }}>{t("rest.tab.team")}</h1>
      <p className="muted">{t("rest.team.hint")}</p>
      <InviteForm outlets={outlets} />

      <h2 className="menu-cat">{t("rest.team.people")}</h2>
      {(change.isError || cancel.isError || team.isError) && (
        <p className="error" role="alert">
          {t("common.error")}
        </p>
      )}
      {team.isPending && <p className="muted">{t("common.wait")}</p>}
      {team.data && others.length === 0 && <div className="empty">{t("rest.team.alone")}</div>}
      {others.map((m) => (
        <Member key={m.id} m={m} outlets={outlets} onChange={(roles) => change.mutate({ id: m.id, roles })} />
      ))}

      {others.some((m) => m.roles.some((r) => r.role === "restaurant_owner")) && <p className="muted hint">{t("rest.team.ownerNote")}</p>}

      {team.data && team.data.invites.length > 0 && (
        <>
          <h2 className="menu-cat">{t("rest.team.pending")}</h2>
          {team.data.invites.map((i) => (
            <div className="menu-row team-row" key={i.id}>
              <div className="title">
                <strong className="team-email">{i.email}</strong>
                <div className="muted hint">
                  {t(ROLE_LABEL[i.role])}: {i.restaurant_ids.map(nameOf).join(", ")}
                </div>
                <div className="muted hint">
                  {t("rest.team.until", { date: new Intl.DateTimeFormat(`${locale}-IN`, { day: "numeric", month: "short" }).format(new Date(i.expires_at)) })}
                </div>
              </div>
              <button className="btn btn-small" onClick={() => cancel.mutate(i.id)}>
                {t("rest.team.cancel")}
              </button>
            </div>
          ))}
        </>
      )}

      <Outlets outlets={outlets} />
    </main>
  );
}

function InviteForm({ outlets }: { outlets: Outlet[] }) {
  const { api } = useSession();
  const { t } = useI18n();
  const qc = useQueryClient();
  const here = useRestaurant().id;
  const [email, setEmail] = useState("");
  const [role, setRoleName] = useState<TeamRoleName>("restaurant_staff");
  const [picked, setPicked] = useState<string[]>([here]);
  const [copied, setCopied] = useState(false);
  const send = useMutation({
    mutationFn: async () => {
      const { data, error, response } = await api.identity.POST("/v1/team/invites", {
        body: { email: email.trim(), role, restaurant_ids: picked },
      });
      if (error) throw new Error(response.status === 429 ? "rest.team.tooMany" : response.status === 400 ? "rest.team.badEmail" : "common.error");
      return { email: data.invite.email, link: inviteLink(window.location.origin, data.token) };
    },
    onSuccess: () => {
      setEmail("");
      setCopied(false);
      void qc.invalidateQueries({ queryKey: KEY });
    },
  });
  const sent = send.data;

  return (
    <form
      className="card"
      noValidate
      onSubmit={(e: FormEvent) => {
        e.preventDefault();
        send.mutate();
      }}
    >
      <h2 style={{ marginTop: 0, fontSize: 18 }}>{t("rest.team.inviteTitle")}</h2>
      <div className="field">
        <label htmlFor="invite-email">{t("rest.team.email")}</label>
        <input
          id="invite-email"
          type="email"
          autoComplete="off"
          value={email}
          onChange={(e) => {
            setEmail(e.target.value);
            if (!send.isPending) send.reset();
          }}
        />
      </div>
      <fieldset className="team-set">
        <legend>{t("rest.team.role")}</legend>
        {TEAM_ROLES.map((r) => (
          <label className="team-role" key={r}>
            <input type="radio" name="role" checked={role === r} onChange={() => setRoleName(r)} />
            <span>
              <strong>{t(ROLE_LABEL[r])}</strong>
              <span className="muted hint">{t(r === "restaurant_manager" ? "rest.role.managerCan" : "rest.role.kitchenCan")}</span>
            </span>
          </label>
        ))}
      </fieldset>
      {outlets.length > 1 && (
        <fieldset className="team-set">
          <legend>{t("rest.team.outlets")}</legend>
          {outlets.map((o) => (
            <label className="check" key={o.id} style={{ marginRight: 16 }}>
              <input type="checkbox" checked={picked.includes(o.id)} onChange={(e) => setPicked(e.target.checked ? [...picked, o.id] : picked.filter((x) => x !== o.id))} />
              {o.name || "…"}
            </label>
          ))}
        </fieldset>
      )}
      {send.isError && (
        <p className="error" role="alert">
          {t(send.error.message as MessageKey)}
        </p>
      )}
      <button className="btn btn-primary" disabled={send.isPending || !email.trim() || picked.length === 0}>
        {send.isPending ? t("common.wait") : t("rest.team.create")}
      </button>
      {sent && (
        <div className="team-link" role="status">
          <strong>{t("rest.team.linkTitle", { email: sent.email })}</strong>
          <p className="muted hint">{t("rest.team.linkHint")}</p>
          <div className="secret" data-testid="invite-link">
            {sent.link}
          </div>
          <div className="actions" style={{ marginTop: 10 }}>
            <button
              type="button"
              className="btn"
              onClick={() => {
                void navigator.clipboard.writeText(sent.link).then(() => setCopied(true));
              }}
            >
              {copied ? t("rest.team.copied") : t("rest.team.copy")}
            </button>
            <a className="btn" target="_blank" rel="noreferrer" href={`https://wa.me/?text=${encodeURIComponent(t("rest.team.message", { link: sent.link }))}`}>
              {t("rest.team.whatsapp")}
            </a>
          </div>
        </div>
      )}
    </form>
  );
}

function Member({ m, outlets, onChange }: { m: TeamMember; outlets: Outlet[]; onChange: (roles: TeamRole[]) => void }) {
  const { t } = useI18n();
  const [asking, setAsking] = useState(false);
  const owner = m.roles.some((r) => r.role === "restaurant_owner");
  return (
    <div className="menu-row team-row">
      <div className="title">
        <strong>{m.full_name}</strong>
        <div className="muted hint team-email">{m.email}</div>
        {!m.totp_enabled && <div className="hint team-new">{t("rest.team.notYet")}</div>}
      </div>
      {owner ? (
        <span className="pill">{t("rest.role.owner")}</span>
      ) : asking ? (
        <div className="team-ask" role="alert">
          <span>{t("rest.team.removeAsk", { name: m.full_name })}</span>
          <button className="btn btn-small btn-danger" onClick={() => onChange([])}>
            {t("rest.team.remove")}
          </button>
          <button className="btn btn-small" autoFocus onClick={() => setAsking(false)}>
            {t("rest.team.keep")}
          </button>
        </div>
      ) : (
        <>
          <div className="team-access">
            {outlets.map((o) => (
              <label key={o.id}>
                {outlets.length > 1 && <span className="hint">{o.name || "…"}</span>}
                <select
                  aria-label={`${m.full_name}, ${o.name}`}
                  value={m.roles.find((r) => r.restaurant_id === o.id)?.role ?? ""}
                  onChange={(e) => {
                    const next = setRole(m.roles, o.id, e.target.value as TeamRoleName | "");
                    if (next.length) onChange(next);
                    else setAsking(true);
                  }}
                >
                  {outlets.length > 1 && <option value="">{t("rest.role.none")}</option>}
                  {TEAM_ROLES.map((r) => (
                    <option key={r} value={r}>
                      {t(ROLE_LABEL[r])}
                    </option>
                  ))}
                </select>
              </label>
            ))}
          </div>
          <button className="btn btn-small btn-danger" onClick={() => setAsking(true)}>
            {t("rest.team.remove")}
          </button>
        </>
      )}
    </div>
  );
}

function Outlets({ outlets }: { outlets: Outlet[] }) {
  const { api } = useSession();
  const { t } = useI18n();
  const router = useRouter();
  const qc = useQueryClient();
  const add = useMutation({
    mutationFn: async () => {
      const { data, error } = await api.catalog.POST("/v1/partner/application/another");
      if (error) throw new Error(error.error.message);
      qc.setQueryData(["application"], data);
      router.push("/onboarding");
    },
  });
  return (
    <section className="card" style={{ marginTop: 24 }}>
      <h2 style={{ marginTop: 0, fontSize: 18 }}>{t("rest.outlet.title")}</h2>
      <ul>
        {outlets.map((o) => (
          <li key={o.id}>{o.name || "…"}</li>
        ))}
      </ul>
      <p className="muted">{t("rest.outlet.hint")}</p>
      {add.isError && (
        <p className="error" role="alert">
          {t("common.error")}
        </p>
      )}
      <button className="btn" disabled={add.isPending} onClick={() => add.mutate()}>
        {add.isPending ? t("common.wait") : t("rest.outlet.add")}
      </button>
    </section>
  );
}
