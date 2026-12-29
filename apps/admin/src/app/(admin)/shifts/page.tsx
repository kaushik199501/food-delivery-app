"use client";

import type { AdminShift, Boost, BoostReason } from "@fd/api-client";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { Fragment, useState, type FormEvent } from "react";

import { Empty, ErrorNote, Pill, rupees, when } from "@/components/ui";
import { hasAny } from "@/lib/access";
import { kolkataToday } from "@/lib/riders";
import { useSession } from "@/lib/session";
import { BOOST_LABEL, shiftBody, shiftDay, shiftHours, shiftState, type ShiftForm } from "@/lib/shifts";

const failure = (e: unknown, fallback: string) => new Error((e as { error?: { message?: string } } | undefined)?.error?.message ?? fallback);

/** Rider shifts (hours, places, attendance) and extra pay per trip in rain or a rush. */
export default function ShiftsPage() {
  const { api, tokens } = useSession();
  const canEdit = hasAny(tokens?.user.roles ?? [], "staff_ops");
  const zones = useQuery({
    queryKey: ["zone-names"],
    queryFn: async () => (await api.catalog.GET("/v1/zones")).data?.zones ?? [],
    staleTime: 5 * 60_000,
  });
  const zoneName = (id?: string) => (id ? (zones.data?.find((z) => z.id === id)?.name ?? "One zone") : "All zones");
  const options = (
    <>
      <option value="">All zones</option>
      {zones.data?.map((z) => (
        <option key={z.id} value={z.id}>
          {z.name}
        </option>
      ))}
    </>
  );
  return (
    <main>
      <h1>Shifts and extra pay</h1>
      <Boosts canEdit={canEdit} zoneName={zoneName} options={options} />
      <Shifts canEdit={canEdit} zoneName={zoneName} options={options} />
    </main>
  );
}

type Shared = { canEdit: boolean; zoneName: (id?: string) => string; options: React.ReactNode };

function Boosts({ canEdit, zoneName, options }: Shared) {
  const { api } = useSession();
  const qc = useQueryClient();
  const [form, setForm] = useState({ zoneId: "", reason: "rain" as BoostReason, extra: "15", hours: "2" });
  const list = useQuery({
    queryKey: ["boosts"],
    queryFn: async () => {
      const { data } = await api.dispatch.GET("/v1/dispatch/admin/boosts", { cache: "no-store" });
      if (!data) throw new Error("Could not load extra pay");
      return data.boosts;
    },
    refetchInterval: 60_000,
  });
  const start = useMutation({
    mutationFn: async () => {
      const { data, error } = await api.dispatch.POST("/v1/dispatch/admin/boosts", {
        body: { zone_id: form.zoneId || null, reason: form.reason, extra_paise: Math.round(Number(form.extra) * 100), hours: Number(form.hours) },
      });
      if (!data) throw failure(error, "Could not switch it on");
    },
    onSettled: () => qc.invalidateQueries({ queryKey: ["boosts"] }),
  });
  const stop = useMutation({
    mutationFn: async (b: Boost) => {
      const { error } = await api.dispatch.DELETE("/v1/dispatch/admin/boosts", { params: { query: b.zone_id ? { zone_id: b.zone_id } : {} } });
      if (error) throw failure(error, "Could not switch it off");
    },
    // Off at once; back again if the server says no.
    onMutate: (b) => {
      const before = qc.getQueryData<Boost[]>(["boosts"]);
      qc.setQueryData<Boost[]>(["boosts"], (rows) => rows?.filter((r) => r.id !== b.id));
      return { before };
    },
    onError: (_e, _b, ctx) => qc.setQueryData(["boosts"], ctx?.before),
    onSettled: () => qc.invalidateQueries({ queryKey: ["boosts"] }),
  });
  return (
    <section className="panel">
      <h2>Extra pay per trip</h2>
      <p className="muted">
        For rain or a rush. Riders see it on their home screen and in each offer. A trip pays the higher of this and the rider&apos;s share of the customer&apos;s surge fee, never
        both. It ends by itself.
      </p>
      <ErrorNote error={list.error ?? start.error ?? stop.error} />
      {(list.data ?? []).map((b) => (
        <div key={b.id} className="actions">
          <Pill value="active" label="on" /> <strong>{rupees(b.extra_paise)}</strong> {BOOST_LABEL[b.reason]} · {zoneName(b.zone_id)} · until {when(b.ends_at)}
          {canEdit && (
            <button className="btn btn-small" onClick={() => stop.mutate(b)}>
              Switch off
            </button>
          )}
        </div>
      ))}
      {list.data?.length === 0 && <p className="muted">Nothing is on now.</p>}
      {canEdit && (
        <form
          onSubmit={(e) => {
            e.preventDefault();
            start.mutate();
          }}
        >
          <div className="form-grid">
            <label className="field">
              <span>Zone</span>
              <select value={form.zoneId} onChange={(e) => setForm({ ...form, zoneId: e.target.value })}>
                {options}
              </select>
            </label>
            <label className="field">
              <span>Why</span>
              <select value={form.reason} onChange={(e) => setForm({ ...form, reason: e.target.value as BoostReason })}>
                {Object.entries(BOOST_LABEL).map(([k, v]) => (
                  <option key={k} value={k}>
                    {v}
                  </option>
                ))}
              </select>
            </label>
            <label className="field">
              <span>Extra per trip (₹)</span>
              <input type="number" min={1} max={100} required value={form.extra} onChange={(e) => setForm({ ...form, extra: e.target.value })} />
            </label>
            <label className="field">
              <span>For how many hours</span>
              <input type="number" min={1} max={12} required value={form.hours} onChange={(e) => setForm({ ...form, hours: e.target.value })} />
            </label>
          </div>
          <div className="actions">
            <button className="btn btn-primary" disabled={start.isPending}>
              {start.isPending ? "Switching on…" : "Switch on"}
            </button>
            <span className="muted">Replaces what is on for the same zone.</span>
          </div>
        </form>
      )}
    </section>
  );
}

const TONE = { upcoming: "scheduled", running: "active", over: "ok", cancelled: "cancelled" } as const;

function Shifts({ canEdit, zoneName, options }: Shared) {
  const { api } = useSession();
  const qc = useQueryClient();
  const [from, setFrom] = useState(() => kolkataToday());
  const [form, setForm] = useState<ShiftForm>(() => ({
    zoneId: "",
    date: kolkataToday(new Date(Date.now() + 86_400_000)),
    start: "18:00",
    end: "22:00",
    days: "1",
    seats: "10",
    bonus: "50",
  }));
  const [problem, setProblem] = useState("");
  const [openId, setOpenId] = useState<string | null>(null);
  const list = useQuery({
    queryKey: ["shifts", from],
    queryFn: async () => {
      const { data, error } = await api.dispatch.GET("/v1/dispatch/admin/shifts", { params: { query: { from } }, cache: "no-store" });
      if (!data) throw failure(error, "Could not load shifts");
      return { rows: data.shifts, at: Date.now() };
    },
    enabled: !!from,
    refetchInterval: 60_000,
    placeholderData: (p) => p,
  });
  const create = useMutation({
    mutationFn: async (body: Exclude<ReturnType<typeof shiftBody>, string>) => {
      const { data, error } = await api.dispatch.POST("/v1/dispatch/admin/shifts", { body });
      if (!data) throw failure(error, "Could not open the shift");
      return data.created;
    },
    onSettled: () => qc.invalidateQueries({ queryKey: ["shifts"] }),
  });
  const cancel = useMutation({
    mutationFn: async (s: AdminShift) => {
      const { error } = await api.dispatch.POST("/v1/dispatch/admin/shifts/{id}/cancel", { params: { path: { id: s.id } } });
      if (error) throw failure(error, "Could not call it off");
    },
    onSettled: () => qc.invalidateQueries({ queryKey: ["shifts"] }),
  });
  function submit(e: FormEvent) {
    e.preventDefault();
    const body = shiftBody(form);
    if (typeof body === "string") return setProblem(body);
    setProblem("");
    create.mutate(body);
  }
  const set = (k: keyof ShiftForm) => (e: { target: { value: string } }) => setForm((f) => ({ ...f, [k]: e.target.value }));
  const rows = list.data?.rows ?? [];
  return (
    <>
      {canEdit && (
        <form className="panel" onSubmit={submit}>
          <h2>Open a shift</h2>
          <p className="muted">
            Riders of the zone can book a place up to 7 days ahead and get a reminder 30 minutes before. Time online is counted by itself; the bonus is paid for turning up.
          </p>
          <ErrorNote error={create.error} />
          <div className="form-grid">
            <label className="field">
              <span>Zone</span>
              <select value={form.zoneId} onChange={set("zoneId")}>
                {options}
              </select>
            </label>
            <label className="field">
              <span>Date</span>
              <input type="date" required value={form.date} min={kolkataToday()} onChange={set("date")} />
            </label>
            <label className="field">
              <span>Start</span>
              <input type="time" required value={form.start} onChange={set("start")} />
            </label>
            <label className="field">
              <span>End</span>
              <input type="time" required value={form.end} onChange={set("end")} />
              <small className="muted">Earlier than the start means the next morning</small>
            </label>
            <label className="field">
              <span>Days in a row</span>
              <input type="number" min={1} max={14} required value={form.days} onChange={set("days")} />
            </label>
            <label className="field">
              <span>Riders needed</span>
              <input type="number" min={1} max={500} required value={form.seats} onChange={set("seats")} />
            </label>
            <label className="field">
              <span>Bonus for turning up (₹)</span>
              <input type="number" min={0} max={2000} value={form.bonus} onChange={set("bonus")} />
            </label>
          </div>
          {problem && (
            <p className="bad-text" role="alert">
              {problem}
            </p>
          )}
          <div className="actions">
            <button className="btn btn-primary" disabled={create.isPending}>
              {create.isPending ? "Opening…" : "Open shift"}
            </button>
            {create.data ? (
              <span className="ok-text" role="status">
                {create.data === 1 ? "Shift opened." : `${create.data} shifts opened.`}
              </span>
            ) : null}
          </div>
        </form>
      )}
      <div className="filters">
        <label htmlFor="s-from">14 days from</label>
        <input id="s-from" type="date" value={from} onChange={(e) => setFrom(e.target.value)} />
      </div>
      <ErrorNote error={list.error ?? cancel.error} />
      {rows.length === 0 && !list.isPending ? (
        <Empty>No shifts in these days.</Empty>
      ) : (
        <table className="grid">
          <thead>
            <tr>
              <th>When</th>
              <th>Zone</th>
              <th>Status</th>
              <th className="num">Riders</th>
              <th className="num">Bonus</th>
              <th />
            </tr>
          </thead>
          <tbody>
            {rows.map((s) => {
              const state = shiftState(s, list.data!.at);
              return (
                <Fragment key={s.id}>
                  <tr>
                    <td>
                      {shiftDay(s)}
                      <div className="muted">{shiftHours(s)}</div>
                    </td>
                    <td>{zoneName(s.zone_id)}</td>
                    <td>
                      <Pill value={TONE[state]} label={state === "cancelled" ? "called off" : state} />
                    </td>
                    <td className="num">{state === "over" ? `${s.attended} came, ${s.missed} missed` : `${s.booked} of ${s.seats}`}</td>
                    <td className="num">{s.bonus_paise ? rupees(s.bonus_paise) : "—"}</td>
                    <td>
                      <div className="actions">
                        {s.booked + s.attended + s.missed > 0 && (
                          <button className="btn btn-small" aria-expanded={openId === s.id} onClick={() => setOpenId(openId === s.id ? null : s.id)}>
                            {openId === s.id ? "Hide riders" : "Riders"}
                          </button>
                        )}
                        {canEdit && state === "upcoming" && (
                          <button
                            className="btn btn-small"
                            disabled={cancel.isPending}
                            onClick={() => {
                              if (s.booked === 0 || window.confirm(`${s.booked} riders booked this shift. Call it off and tell them?`)) cancel.mutate(s);
                            }}
                          >
                            Call off
                          </button>
                        )}
                      </div>
                    </td>
                  </tr>
                  {openId === s.id && (
                    <tr>
                      <td colSpan={6}>
                        <ShiftRiders id={s.id} />
                      </td>
                    </tr>
                  )}
                </Fragment>
              );
            })}
          </tbody>
        </table>
      )}
    </>
  );
}

const WORD: Record<string, string> = { booked: "booked", cancelled: "cancelled", attended: "came", missed: "missed" };

function ShiftRiders({ id }: { id: string }) {
  const { api } = useSession();
  const list = useQuery({
    queryKey: ["shift-riders", id],
    queryFn: async () => {
      const { data } = await api.dispatch.GET("/v1/dispatch/admin/shifts/{id}/riders", { params: { path: { id } }, cache: "no-store" });
      if (!data) throw new Error("Could not load the riders");
      return data.riders;
    },
    refetchInterval: 60_000,
  });
  if (list.isPending) return <p className="muted">Loading…</p>;
  if (list.error) return <ErrorNote error={list.error} />;
  return (
    <ul>
      {list.data?.map((r) => (
        <li key={r.rider_id}>
          {r.name || r.rider_id.slice(0, 8)} · {WORD[r.status] ?? r.status} · online {r.online_minutes} min
          {r.last_seen_at ? ` · last seen ${when(r.last_seen_at)}` : ""}
          {r.bonus_paise > 0 ? ` · ${rupees(r.bonus_paise)} bonus` : ""}
        </li>
      ))}
    </ul>
  );
}
