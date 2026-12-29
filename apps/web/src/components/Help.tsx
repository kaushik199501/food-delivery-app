"use client";

import type { Order, OrderHelp, Ticket, TicketIssue } from "@fd/api-client";
import { errorKey } from "@fd/customer-core/errors";
import { canRefundToSource, ISSUE_TEXT, ITEM_ISSUES, MAX_PHOTOS, missingStep, pickedLines, pickedValue, type Picks, setPick, ticketState } from "@fd/customer-core/help";
import type { MessageKey } from "@fd/i18n/format";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import Link from "next/link";
import { useEffect, useRef, useState } from "react";

import { useI18n } from "@/lib/i18n";
import { useOrder } from "@/lib/orders";
import { type ApiFailure, fail } from "@/lib/place";
import { mine, useSession } from "@/lib/session";

import { NeedLogin } from "./NeedLogin";
import { Button, Field, Retry, Spinner, VegMark } from "./ui";

const HELP_ERRORS: Record<string, MessageKey> = { too_late: "help.tooLate", photo_needed: "help.needPhoto", pick_items: "help.needItems", bad_photo: "help.badPhoto", already_reported: "help.already" };

export function Help({ id }: { id: string }) {
  return (
    <NeedLogin>
      <Page id={id} />
    </NeedLogin>
  );
}

/** Pick what went wrong, then the dishes and a photo. Small problems are refunded on the spot; a person answers the rest. */
function Page({ id }: { id: string }) {
  const { t, date } = useI18n();
  const { api } = useSession();
  const [issue, setIssue] = useState<TicketIssue | null>(null);
  const order = useOrder(id);
  const help = useQuery({
    queryKey: ["order", id, "help"],
    meta: mine,
    refetchInterval: (q) => (q.state.data?.ticket?.status === "open" ? 60_000 : false),
    queryFn: async () => {
      const { data, error } = await api.orders.GET("/v1/orders/{id}/help", { params: { path: { id } } });
      if (error) fail(error);
      return data;
    },
  });
  const h = help.data;
  const o = order.data;
  if ((help.isError && !h) || (order.isError && !o)) return <Retry onRetry={() => void Promise.all([help.refetch(), order.refetch()])} />;
  if (!h || !o) return <Spinner />;
  return (
    <div className="wrap narrow page stack">
      <p>
        <Link href={`/orders/${id}`}>{t("order.code", { code: o.code })}</Link>, {o.restaurant_name}
      </p>
      {h.ticket ? (
        <TicketView ticket={h.ticket} replyHours={h.reply_hours} />
      ) : issue ? (
        <Form key={issue} issue={issue} h={h} o={o} onBack={() => setIssue(null)} refresh={() => void help.refetch()} />
      ) : (
        <>
          <h1>{t("help.title")}</h1>
          {h.complain_until ? (
            <p className="muted">{t("help.until", { time: date(h.complain_until, { weekday: "short", hour: "numeric", minute: "2-digit" }) })}</p>
          ) : o.status === "delivered" ? (
            <p className="muted">{t("help.lateHint")}</p>
          ) : null}
          <ul className="rows">
            {h.issues.map((k) => (
              <li key={k}>
                <button type="button" className="row-link" style={{ background: "none", border: 0, width: "100%", textAlign: "left" }} onClick={() => setIssue(k)}>
                  <h3>{t(ISSUE_TEXT[k].title)}</h3>
                  <span />
                  <span className="muted">{t(ISSUE_TEXT[k].hint)}</span>
                </button>
              </li>
            ))}
          </ul>
          <Link href="/chat/support">{t("help.open")}</Link>
        </>
      )}
    </div>
  );
}

function Form({ issue, h, o, onBack, refresh }: { issue: TicketIssue; h: OrderHelp; o: Order; onBack: () => void; refresh: () => void }) {
  const { t, money } = useI18n();
  const { api } = useSession();
  const qc = useQueryClient();
  const [picks, setPicks] = useState<Picks>({});
  const [photos, setPhotos] = useState<{ file: File; url: string }[]>([]);
  const [note, setNote] = useState("");
  const [refundTo, setRefundTo] = useState<"wallet" | "source">("wallet");
  const urls = useRef<string[]>([]);
  useEffect(() => {
    const made = urls.current;
    return () => made.forEach((u) => URL.revokeObjectURL(u));
  }, []);

  const send = useMutation({
    mutationFn: async () => {
      const form = new FormData();
      form.append("ticket", JSON.stringify({ issue, items: ITEM_ISSUES.includes(issue) ? pickedLines(picks) : [], note: note.trim(), refund_to: refundTo }));
      photos.forEach((p) => form.append("photo", p.file));
      const { data, error } = await api.orders.POST("/v1/orders/{id}/tickets", { params: { path: { id: o.id } }, body: form as never, bodySerializer: () => form });
      if (error || !data) fail(error);
      return data;
    },
    onSuccess: (tk) => {
      qc.setQueryData<OrderHelp>(["order", o.id, "help"], (old) => (old ? { ...old, issues: [], ticket: tk } : old));
      void qc.invalidateQueries({ queryKey: ["wallet"] });
    },
    onError: (e: ApiFailure) => {
      if (e.body?.error?.code === "already_reported") refresh();
    },
  });
  const code = (send.error as ApiFailure | null)?.body?.error?.code;
  const need = missingStep(issue, picks, photos.length, note, h.photo_issues);
  const words = issue === "payment" || issue === "other";

  function addPhotos(files: FileList | null) {
    const more = Array.from(files ?? [])
      .slice(0, MAX_PHOTOS - photos.length)
      .map((file) => ({ file, url: URL.createObjectURL(file) }));
    urls.current.push(...more.map((m) => m.url));
    setPhotos((p) => [...p, ...more]);
  }

  return (
    <form
      className="stack"
      onSubmit={(e) => {
        e.preventDefault();
        if (!need) send.mutate();
      }}
    >
      <h1>{t(ISSUE_TEXT[issue].title)}</h1>
      <div>
        <Button kind="link" onClick={onBack}>
          {t("web.otherProblem")}
        </Button>
      </div>
      {ITEM_ISSUES.includes(issue) ? (
        <section className="section">
          <h2>{t("help.whichItems")}</h2>
          {o.items.map((l) => {
            const n = l.line_no ? (picks[l.line_no] ?? 0) : 0;
            const change = (d: number) => l.line_no && setPicks((p) => setPick(p, l.line_no!, n + d, l.quantity));
            return (
              <div key={l.line_no ?? l.item_id} className="between">
                <span>
                  <VegMark veg={l.is_veg} /> {l.name} <span className="muted small">{t("help.ordered", { count: l.quantity })}</span>
                </span>
                <span className="stepper">
                  <button type="button" disabled={n === 0} aria-label={t("help.less", { name: l.name })} onClick={() => change(-1)}>
                    −
                  </button>
                  <span aria-live="polite">{n}</span>
                  <button type="button" disabled={n >= l.quantity} aria-label={t("help.more", { name: l.name })} onClick={() => change(1)}>
                    +
                  </button>
                </span>
              </div>
            );
          })}
          {pickedLines(picks).length ? <p className="muted">{t("help.worth", { amount: money(pickedValue(o, picks)) })}</p> : null}
        </section>
      ) : null}
      {h.photo_issues.includes(issue) ? (
        <section className="section">
          <h2>{t("help.photoTitle")}</h2>
          <p className="muted">{t("help.photoHint")}</p>
          <div className="photo-row">
            {photos.map((p, n) => (
              <div key={p.url}>
                <img src={p.url} alt="" />
                <Button kind="link" aria-label={t("help.removePhoto", { n: n + 1 })} onClick={() => setPhotos((all) => all.filter((x) => x !== p))}>
                  {t("help.remove")}
                </Button>
              </div>
            ))}
          </div>
          {photos.length < MAX_PHOTOS ? (
            <label className="field">
              <span className="sr">{t("help.photoTitle")}</span>
              <input
                type="file"
                accept="image/jpeg,image/png,image/webp"
                multiple
                onChange={(e) => {
                  addPhotos(e.target.files);
                  e.target.value = "";
                }}
              />
            </label>
          ) : null}
        </section>
      ) : null}
      <Field area label={t(words ? "help.noteNeeded" : "help.noteOptional")} placeholder={t("help.notePlaceholder")} maxLength={1000} value={note} onChange={(e) => setNote(e.target.value)} />
      {canRefundToSource(o) && !words ? (
        <fieldset>
          <legend className="strong">{t("help.refundTo")}</legend>
          {(["wallet", "source"] as const).map((k) => (
            <label key={k} className="option" style={{ paddingBlock: 6 }}>
              <input type="radio" name="refund" checked={refundTo === k} onChange={() => setRefundTo(k)} />
              <span>
                {t(k === "wallet" ? "help.toWallet" : "help.toSource")}
                <small className="muted" style={{ display: "block" }}>
                  {t(k === "wallet" ? "help.toWalletHint" : "help.toSourceHint")}
                </small>
              </span>
            </label>
          ))}
        </fieldset>
      ) : null}
      {send.isError ? (
        <p className="bad" role="alert">
          {t(HELP_ERRORS[code ?? ""] ?? errorKey((send.error as ApiFailure).body))}
        </p>
      ) : null}
      {need ? <p className="muted">{t(need)}</p> : null}
      <Button type="submit" disabled={!!need} busy={send.isPending}>
        {t("help.send")}
      </Button>
    </form>
  );
}

function TicketView({ ticket: k, replyHours }: { ticket: Ticket; replyHours: number }) {
  const { t, money } = useI18n();
  const state = ticketState(k);
  return (
    <>
      <div className={`notice stack ${state.tone === "good" ? "good-box" : ""}`} style={{ gap: 4 }}>
        <h1 aria-live="polite">{t(state.key)}</h1>
        {k.status === "resolved" && k.refund_paise > 0 ? (
          <p className="strong">{t(k.refund_to === "source" ? "help.refundSource" : "help.refundWallet", { amount: money(k.refund_paise) })}</p>
        ) : k.status === "open" ? (
          <p>{t("web.replyWithin", { hours: replyHours })}</p>
        ) : null}
        {k.resolution_note && k.resolution_note !== "Refunded automatically." ? <p>{k.resolution_note}</p> : null}
      </div>
      <h2>{t(ISSUE_TEXT[k.issue].title)}</h2>
      <ul>
        {k.items.map((i) => (
          <li key={i.line_no}>
            {i.quantity} × {i.name}
          </li>
        ))}
      </ul>
      {k.note ? <p className="muted">“{k.note}”</p> : null}
      {k.photos ? <p className="muted">{t("help.photosSent", { count: k.photos })}</p> : null}
      <p className="facts">
        {k.status === "resolved" && k.refund_to !== "source" && k.refund_paise > 0 ? <Link href="/account/wallet">{t("help.seeWallet")}</Link> : null}
        <Link href="/chat/support">{t("help.open")}</Link>
      </p>
    </>
  );
}
