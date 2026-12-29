"use client";

import type { PosDelivery, PosKey, PosSetup } from "@fd/api-client";
import type { MessageKey } from "@fd/i18n";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { useState, type FormEvent } from "react";

import { config } from "@/lib/config";
import { useI18n } from "@/lib/i18n";
import { deliveryState, isBusy, isFailing } from "@/lib/pos";
import { useRestaurant } from "@/lib/restaurant";
import { useSession } from "@/lib/session";

/** Connecting the outlet's till (#48): keys, where orders go, and how the last ones went. Owners only. */
export default function PosPage() {
  const { api } = useSession();
  const { t } = useI18n();
  const { id } = useRestaurant();
  const setup = useQuery({
    queryKey: ["pos", id],
    queryFn: async () => {
      const { data } = await api.orders.GET("/v1/restaurants/{restaurantID}/pos", { params: { path: { restaurantID: id } } });
      if (!data) throw new Error("pos");
      return data;
    },
    refetchInterval: (q) => (q.state.data && isBusy(q.state.data.deliveries) ? 2000 : 30_000),
  });
  const s = setup.data;
  return (
    <main className="page">
      <h1 style={{ marginTop: 0 }}>{t("rest.tab.pos")}</h1>
      <p className="muted">{t("rest.pos.hint")}</p>
      {setup.isPending && <p className="muted">{t("common.wait")}</p>}
      {setup.isError && <p className="error">{t("common.error")}</p>}
      {s && (
        <>
          {isFailing(s.deliveries) && (
            <p className="error" role="alert">
              {t("rest.pos.failing")}
            </p>
          )}
          <Keys keys={s.keys} />
          <Webhook key={s.webhook?.url ?? ""} hook={s.webhook} />
          {s.webhook && <Sent rows={s.deliveries} />}
        </>
      )}
    </main>
  );
}

function Copy({ text }: { text: string }) {
  const { t } = useI18n();
  const [done, setDone] = useState(false);
  return (
    <button type="button" className="btn btn-small" onClick={() => void navigator.clipboard.writeText(text).then(() => setDone(true))}>
      {t(done ? "rest.pos.copied" : "rest.pos.copy")}
    </button>
  );
}

function Keys({ keys }: { keys: PosKey[] }) {
  const { api } = useSession();
  const { t } = useI18n();
  const { id } = useRestaurant();
  const when = useWhen();
  const qc = useQueryClient();
  const cache = ["pos", id];
  const [name, setName] = useState("");
  const [asking, setAsking] = useState<string | null>(null);
  const make = useMutation({
    mutationFn: async () => {
      const { data, error } = await api.orders.POST("/v1/restaurants/{restaurantID}/pos/keys", { params: { path: { restaurantID: id } }, body: { name } });
      if (!data) throw new Error(error?.error.code === "too_many_keys" ? "rest.pos.tooMany" : error?.error.code === "invalid_request" ? "rest.pos.badName" : "common.error");
      return data;
    },
    onSuccess: (d) => {
      setName("");
      qc.setQueryData<PosSetup>(cache, (old) => old && { ...old, keys: [...old.keys, d.key] });
    },
  });
  const remove = useMutation({
    mutationFn: async (keyID: string) => {
      const { error } = await api.orders.DELETE("/v1/restaurants/{restaurantID}/pos/keys/{keyID}", { params: { path: { restaurantID: id, keyID } } });
      if (error) throw new Error("pos");
    },
    onMutate: async (keyID) => {
      setAsking(null);
      await qc.cancelQueries({ queryKey: cache });
      const before = qc.getQueryData<PosSetup>(cache);
      qc.setQueryData<PosSetup>(cache, (old) => old && { ...old, keys: old.keys.filter((k) => k.id !== keyID) });
      return { before };
    },
    onError: (_e, _v, c) => qc.setQueryData(cache, c?.before),
    onSettled: () => qc.invalidateQueries({ queryKey: cache }),
  });
  return (
    <section className="card">
      <h2 style={{ marginTop: 0, fontSize: 18 }}>{t("rest.pos.step1")}</h2>
      <p className="muted hint">{t("rest.pos.keyHint")}</p>
      {remove.isError && (
        <p className="error" role="alert">
          {t("common.error")}
        </p>
      )}
      {keys.map((k) => (
        <div className="menu-row team-row" key={k.id}>
          <div className="title">
            <strong>{k.name}</strong>
            <div className="muted hint">
              {t("rest.pos.ends", { hint: k.hint })}
              <br />
              {k.last_used_at ? t("rest.pos.used", { when: when(k.last_used_at) }) : t("rest.pos.unused")}
            </div>
          </div>
          {asking === k.id ? (
            <div role="alert">
              <p style={{ margin: "0 0 8px" }}>{t("rest.pos.removeAsk")}</p>
              <div className="actions">
                <button className="btn btn-small btn-danger" onClick={() => remove.mutate(k.id)}>
                  {t("rest.pos.remove")}
                </button>
                <button className="btn btn-small" onClick={() => setAsking(null)}>
                  {t("common.cancel")}
                </button>
              </div>
            </div>
          ) : (
            <button className="btn btn-small" onClick={() => setAsking(k.id)}>
              {t("rest.pos.remove")}
            </button>
          )}
        </div>
      ))}
      <form
        noValidate
        style={{ marginTop: 14 }}
        onSubmit={(e: FormEvent) => {
          e.preventDefault();
          make.mutate();
        }}
      >
        <div className="field">
          <label htmlFor="pos-name">{t("rest.pos.name")}</label>
          <input id="pos-name" value={name} maxLength={40} placeholder={t("rest.pos.nameEx")} onChange={(e) => setName(e.target.value)} />
        </div>
        {make.isError && (
          <p className="error" role="alert">
            {t(make.error.message as MessageKey)}
          </p>
        )}
        <button className="btn btn-primary" disabled={make.isPending || name.trim().length < 2}>
          {make.isPending ? t("common.wait") : t("rest.pos.make")}
        </button>
      </form>
      {make.data && (
        <div className="team-link" role="status">
          <strong>{t("rest.pos.once")}</strong>
          <div className="secret" data-testid="pos-key" style={{ margin: "8px 0" }}>
            {make.data.secret}
          </div>
          <Copy text={make.data.secret} />
        </div>
      )}
      {keys.length > 0 && (
        <div style={{ marginTop: 14 }}>
          <div style={{ fontWeight: 600, fontSize: 14, marginBottom: 6 }}>{t("rest.pos.api")}</div>
          <div className="secret">{config.ordersUrl}/v1/pos</div>
        </div>
      )}
    </section>
  );
}

function Webhook({ hook }: { hook: PosSetup["webhook"] }) {
  const { api } = useSession();
  const { t } = useI18n();
  const { id } = useRestaurant();
  const qc = useQueryClient();
  const [url, setUrl] = useState(hook?.url ?? "");
  const [shown, setShown] = useState(false);
  const [asking, setAsking] = useState(false);
  const save = useMutation({
    mutationFn: async (body: { url: string; new_secret?: boolean }) => {
      const { data, error } = await api.orders.PUT("/v1/restaurants/{restaurantID}/pos/webhook", { params: { path: { restaurantID: id } }, body });
      if (!data) throw new Error(error?.error.code === "bad_address" ? "rest.pos.badUrl" : "common.error");
      return data;
    },
    onSuccess: (d) => {
      setAsking(false);
      qc.setQueryData(["pos", id], d);
    },
  });
  return (
    <section className="card">
      <h2 style={{ marginTop: 0, fontSize: 18 }}>{t("rest.pos.step2")}</h2>
      <p className="muted hint">{t("rest.pos.urlHint")}</p>
      <form
        noValidate
        onSubmit={(e: FormEvent) => {
          e.preventDefault();
          save.mutate({ url });
        }}
      >
        <div className="field">
          <label htmlFor="pos-url">{t("rest.pos.url")}</label>
          <input id="pos-url" type="url" inputMode="url" autoComplete="off" maxLength={500} value={url} onChange={(e) => setUrl(e.target.value)} />
        </div>
        {save.isError && (
          <p className="error" role="alert">
            {t(save.error.message as MessageKey)}
          </p>
        )}
        <div className="actions">
          <button className="btn btn-primary" disabled={save.isPending || !url.trim() || url.trim() === hook?.url}>
            {save.isPending ? t("common.wait") : t("rest.pos.save")}
          </button>
          {hook && (
            <button type="button" className="btn" disabled={save.isPending} onClick={() => save.mutate({ url: "" })}>
              {t("rest.pos.stop")}
            </button>
          )}
        </div>
      </form>
      {hook && (
        <div style={{ marginTop: 16 }}>
          <div style={{ fontWeight: 600, fontSize: 14, marginBottom: 6 }}>{t("rest.pos.secret")}</div>
          {shown && (
            <div className="secret" style={{ marginBottom: 8 }}>
              {hook.secret}
            </div>
          )}
          {asking ? (
            <div role="alert">
              <p style={{ margin: "0 0 8px" }}>{t("rest.pos.newSecretAsk")}</p>
              <div className="actions">
                <button type="button" className="btn btn-small btn-danger" disabled={save.isPending} onClick={() => save.mutate({ url: hook.url, new_secret: true })}>
                  {t("rest.pos.newSecret")}
                </button>
                <button type="button" className="btn btn-small" onClick={() => setAsking(false)}>
                  {t("common.cancel")}
                </button>
              </div>
            </div>
          ) : (
            <div className="actions">
              {shown ? (
                <Copy text={hook.secret} />
              ) : (
                <button type="button" className="btn btn-small" onClick={() => setShown(true)}>
                  {t("rest.pos.show")}
                </button>
              )}
              <button type="button" className="btn btn-small" onClick={() => setAsking(true)}>
                {t("rest.pos.newSecret")}
              </button>
            </div>
          )}
        </div>
      )}
    </section>
  );
}

function Sent({ rows }: { rows: PosDelivery[] }) {
  const { api } = useSession();
  const { t } = useI18n();
  const { id } = useRestaurant();
  const when = useWhen();
  const qc = useQueryClient();
  const test = useMutation({
    mutationFn: async () => {
      const { error } = await api.orders.POST("/v1/restaurants/{restaurantID}/pos/webhook/test", { params: { path: { restaurantID: id } } });
      if (error) throw new Error("pos");
    },
    onSettled: () => qc.invalidateQueries({ queryKey: ["pos", id] }),
  });
  const why = (d: PosDelivery) => {
    if (d.error === "response") return t("rest.pos.e.response", { code: d.response_code ?? 0 });
    if (d.error === "address" || d.error === "timeout" || d.error === "connection") return t(`rest.pos.e.${d.error}`);
    return null;
  };
  return (
    <section className="card">
      <div style={{ display: "flex", flexWrap: "wrap", gap: 12, alignItems: "center", justifyContent: "space-between", marginBottom: 12 }}>
        <h2 style={{ margin: 0, fontSize: 18 }}>{t("rest.pos.sent")}</h2>
        <button className="btn btn-small" disabled={test.isPending} onClick={() => test.mutate()}>
          {t("rest.pos.test")}
        </button>
      </div>
      {test.isError && (
        <p className="error" role="alert">
          {t("common.error")}
        </p>
      )}
      {rows.length === 0 && <p className="muted">{t("rest.pos.none")}</p>}
      {rows.map((d) => {
        const state = deliveryState(d);
        const reason = state === "ok" ? null : why(d);
        return (
          <div className="menu-row team-row" key={d.id}>
            <div className="title">
              <strong>{d.event === "test" ? t("rest.pos.testMessage") : t("rest.pos.order", { code: d.order_code })}</strong>
              {d.event !== "test" && <span className="muted"> {t(`rest.pos.s.${d.order_status}` as MessageKey)}</span>}
              <div className="muted hint">{when(d.created_at)}</div>
              {reason && <div className="hint">{reason}</div>}
            </div>
            <span className={state === "ok" ? "pos-ok" : state === "sending" ? "muted" : "pos-bad"}>
              {state === "ok"
                ? `✓ ${t("rest.pos.ok")}`
                : state === "sending"
                  ? t("rest.pos.sending")
                  : state === "retry"
                    ? t("rest.pos.retry", { when: when(d.next_at!) })
                    : `✕ ${t("rest.pos.gaveUp")}`}
            </span>
          </div>
        );
      })}
    </section>
  );
}

function useWhen() {
  const { locale } = useI18n();
  const f = new Intl.DateTimeFormat(`${locale}-IN`, { day: "numeric", month: "short", hour: "numeric", minute: "2-digit", timeZone: "Asia/Kolkata" });
  return (iso: string) => f.format(new Date(iso));
}
