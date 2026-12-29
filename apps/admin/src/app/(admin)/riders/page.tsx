"use client";

import type { AdminRider, Incentive, SOSAlert } from "@fd/api-client";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { useState, type FormEvent } from "react";

import { Empty, ErrorNote, Pill, rupees, when } from "@/components/ui";
import { UserList } from "@/components/UserList";
import { ago, depositPaise, incentiveBody, KYC_LABEL, KYC_TONE, LEVEL_LABEL, kolkataToday, VEHICLE_LABEL } from "@/lib/riders";
import { useSession } from "@/lib/session";

type Tab = "riders" | "sos" | "bonuses" | "logins";

function useZones() {
  const { api } = useSession();
  return useQuery({
    queryKey: ["zone-names"],
    queryFn: async () => (await api.catalog.GET("/v1/zones")).data?.zones ?? [],
    staleTime: 5 * 60_000,
  });
}

/** Delivery partners: documents, cash held and deposits, emergency alerts, bonuses, and logins. */
export default function RidersPage() {
  const [tab, setTab] = useState<Tab>("riders");
  const { api } = useSession();
  // Open alerts are counted on the tab so nobody misses one.
  const open = useQuery({
    queryKey: ["sos", true],
    queryFn: async () => (await api.dispatch.GET("/v1/dispatch/admin/sos", { params: { query: { open: "true" } }, cache: "no-store" })).data?.alerts ?? [],
    refetchInterval: 10_000,
  });
  const openCount = open.data?.length ?? 0;
  return (
    <main>
      <h1>Riders</h1>
      {openCount > 0 && tab !== "sos" ? (
        <div className="banner banner-warn" role="alert">
          {openCount} open SOS alert{openCount > 1 ? "s" : ""}.{" "}
          <button className="btn-plain" onClick={() => setTab("sos")}>
            Open alerts
          </button>
        </div>
      ) : null}
      <div className="filters" role="tablist">
        {(
          [
            ["riders", "Riders"],
            ["sos", openCount > 0 ? `SOS (${openCount})` : "SOS"],
            ["bonuses", "Bonuses"],
            ["logins", "Logins"],
          ] as const
        ).map(([k, label]) => (
          <button key={k} role="tab" aria-selected={tab === k} className="btn btn-small btn-chip" aria-pressed={tab === k} onClick={() => setTab(k)}>
            {label}
          </button>
        ))}
      </div>
      {tab === "riders" ? <RidersTab /> : tab === "sos" ? <SOSTab /> : tab === "bonuses" ? <BonusesTab /> : <UserList title="Rider logins" fixedRole="rider" />}
    </main>
  );
}

function RidersTab() {
  const { api } = useSession();
  const zones = useZones();
  const [status, setStatus] = useState<"" | "none" | "verified" | "failed">("");
  const [q, setQ] = useState("");
  const [search, setSearch] = useState("");
  const [depositFor, setDepositFor] = useState<AdminRider | null>(null);
  const list = useQuery({
    queryKey: ["admin-riders", status, search],
    queryFn: async () => {
      const { data } = await api.dispatch.GET("/v1/dispatch/admin/riders", {
        params: { query: { ...(status ? { kyc_status: status } : {}), ...(search ? { q: search } : {}) } },
        cache: "no-store",
      });
      if (!data) throw new Error("Could not load riders");
      return data.riders;
    },
    refetchInterval: 30_000,
    placeholderData: (p) => p,
  });
  const zoneName = (id?: string) => zones.data?.find((z) => z.id === id)?.name ?? "—";
  const rows = list.data ?? [];
  return (
    <>
      <p className="muted">
        Riders who have opened the app. New riders add their own documents (checks are simulated until a provider is chosen). Riders holding the cash limit get no cash orders until you record a deposit.
      </p>
      <form
        className="filters"
        onSubmit={(e) => {
          e.preventDefault();
          setSearch(q.trim());
        }}
      >
        <label htmlFor="r-kyc">Documents</label>
        <select id="r-kyc" value={status} onChange={(e) => setStatus(e.target.value as typeof status)}>
          <option value="">Any</option>
          <option value="verified">Verified</option>
          <option value="failed">Checks failed</option>
          <option value="none">Not started</option>
        </select>
        <input aria-label="Search by name or number plate" placeholder="Name or number plate" value={q} onChange={(e) => setQ(e.target.value)} />
        <button className="btn btn-small">Search</button>
      </form>
      <ErrorNote error={list.error} />
      {depositFor ? <DepositForm rider={depositFor} onDone={() => setDepositFor(null)} /> : null}
      {rows.length === 0 && !list.isPending ? (
        <Empty>No riders match.</Empty>
      ) : (
        <table className="grid">
          <thead>
            <tr>
              <th>Rider</th>
              <th>Vehicle</th>
              <th>Documents</th>
              <th>Level</th>
              <th>Zone</th>
              <th>Now</th>
              <th className="num">Cash held</th>
              <th />
            </tr>
          </thead>
          <tbody>
            {rows.map((r) => (
              <tr key={r.rider_id}>
                <td>
                  {r.full_name || <span className="muted">No name yet</span>}
                  <div className="muted code">{r.rider_id.slice(0, 8)}</div>
                </td>
                <td>
                  {VEHICLE_LABEL[r.vehicle] ?? r.vehicle}
                  {r.vehicle_number ? <div className="muted code">{r.vehicle_number}</div> : null}
                </td>
                <td>
                  <Pill value={KYC_TONE[r.kyc_status] ?? "pending"} label={KYC_LABEL[r.kyc_status] ?? r.kyc_status} />
                  {Object.entries(r.checks)
                    .filter(([, c]) => c.status === "failed")
                    .map(([k, c]) => (
                      <div key={k} className="muted">
                        {k}: {c.note}
                      </div>
                    ))}
                </td>
                <td>{LEVEL_LABEL[r.level]}</td>
                <td>{zoneName(r.zone_id)}</td>
                <td>{r.busy ? <Pill value="picked_up" label="on a trip" /> : r.online ? <Pill value="active" label="online" /> : <span className="muted">offline</span>}</td>
                <td className="num">{rupees(r.cash_paise)}</td>
                <td>
                  {r.cash_paise > 0 ? (
                    <button className="btn btn-small" onClick={() => setDepositFor(r)}>
                      Record deposit
                    </button>
                  ) : null}
                </td>
              </tr>
            ))}
          </tbody>
        </table>
      )}
    </>
  );
}

function DepositForm({ rider, onDone }: { rider: AdminRider; onDone: () => void }) {
  const { api } = useSession();
  const qc = useQueryClient();
  const [amount, setAmount] = useState(String(rider.cash_paise / 100));
  const [method, setMethod] = useState<"hub" | "upi">("hub");
  const [reference, setReference] = useState("");
  const [problem, setProblem] = useState("");
  const save = useMutation({
    mutationFn: async (paise: number) => {
      const { data, error } = await api.dispatch.POST("/v1/dispatch/admin/riders/{riderID}/deposits", {
        params: { path: { riderID: rider.rider_id } },
        body: { amount_paise: paise, method, reference },
      });
      if (!data) throw new Error((error as { error?: { message?: string } })?.error?.message ?? "Could not record the deposit");
      return data;
    },
    // Optimistic: the cash column drops at once; refetched (or rolled back) after.
    onMutate: async (paise) => {
      await qc.cancelQueries({ queryKey: ["admin-riders"] });
      const snapshots = qc.getQueriesData<AdminRider[]>({ queryKey: ["admin-riders"] });
      qc.setQueriesData<AdminRider[]>({ queryKey: ["admin-riders"] }, (rows) =>
        rows?.map((r) => (r.rider_id === rider.rider_id ? { ...r, cash_paise: r.cash_paise - paise } : r)),
      );
      return { snapshots };
    },
    onError: (_e, _v, ctx) => ctx?.snapshots.forEach(([k, v]) => qc.setQueryData(k, v)),
    onSuccess: onDone,
    onSettled: () => qc.invalidateQueries({ queryKey: ["admin-riders"] }),
  });
  function submit(e: FormEvent) {
    e.preventDefault();
    const p = depositPaise(amount, rider.cash_paise);
    if (typeof p === "string") return setProblem(p);
    setProblem("");
    save.mutate(p);
  }
  return (
    <form className="panel" onSubmit={submit}>
      <h2>
        Cash handed in by {rider.full_name || "this rider"} (holds {rupees(rider.cash_paise)})
      </h2>
      <ErrorNote error={save.error} />
      <div className="form-grid">
        <label className="field">
          <span>Amount</span>
          <span className="with-unit">
            <span className="unit">₹</span>
            <input inputMode="decimal" value={amount} onChange={(e) => setAmount(e.target.value)} required />
          </span>
          {problem ? <small className="bad-text">{problem}</small> : null}
        </label>
        <label className="field">
          <span>How</span>
          <select value={method} onChange={(e) => setMethod(e.target.value as "hub" | "upi")}>
            <option value="hub">Cash at the hub</option>
            <option value="upi">UPI to the company account</option>
          </select>
        </label>
        <label className="field">
          <span>Receipt or UPI reference</span>
          <input value={reference} maxLength={80} onChange={(e) => setReference(e.target.value)} placeholder="Optional" />
        </label>
      </div>
      <div className="actions">
        <button className="btn btn-primary" disabled={save.isPending}>
          {save.isPending ? "Saving…" : "Record deposit"}
        </button>
        <button type="button" className="btn" onClick={onDone}>
          Cancel
        </button>
      </div>
    </form>
  );
}

function SOSTab() {
  const { api } = useSession();
  const qc = useQueryClient();
  const [openOnly, setOpenOnly] = useState(true);
  const [notes, setNotes] = useState<Record<string, string>>({});
  const list = useQuery({
    queryKey: ["sos", openOnly],
    queryFn: async () => {
      const { data } = await api.dispatch.GET("/v1/dispatch/admin/sos", { params: { query: { open: openOnly ? "true" : "false" } }, cache: "no-store" });
      if (!data) throw new Error("Could not load alerts");
      return data.alerts;
    },
    refetchInterval: 10_000,
  });
  const resolve = useMutation({
    mutationFn: async (a: SOSAlert) => {
      const { data, error } = await api.dispatch.POST("/v1/dispatch/admin/sos/{id}/resolve", { params: { path: { id: a.id } }, body: { note: notes[a.id] ?? "" } });
      if (!data) throw new Error((error as { error?: { message?: string } })?.error?.message ?? "Could not close the alert");
      return data;
    },
    onSettled: () => qc.invalidateQueries({ queryKey: ["sos"] }),
  });
  const rows = list.data ?? [];
  return (
    <>
      <p className="muted">
        A rider held the SOS button. Call them first, then call 112 if they don&apos;t answer or need help. Write what was done to close the alert. This list refreshes every 10 seconds.
      </p>
      <div className="filters">
        <button className="btn btn-small btn-chip" aria-pressed={openOnly} onClick={() => setOpenOnly(true)}>
          Open
        </button>
        <button className="btn btn-small btn-chip" aria-pressed={!openOnly} onClick={() => setOpenOnly(false)}>
          All
        </button>
      </div>
      <ErrorNote error={list.error ?? resolve.error} />
      {rows.length === 0 && !list.isPending ? (
        <Empty>{openOnly ? "No open alerts." : "No alerts yet."}</Empty>
      ) : (
        rows.map((a) => (
          <section key={a.id} className="panel">
            <h2>
              {a.resolved_at ? <Pill value="ok" label="closed" /> : <Pill value="bad" label="open" />} {a.rider_name || a.rider_id.slice(0, 8)}
              {a.vehicle_number ? ` · ${a.vehicle_number}` : ""} · {ago(a.created_at)} ({when(a.created_at)})
            </h2>
            {a.lat !== undefined && a.lng !== undefined ? (
              <p>
                <a href={`https://www.google.com/maps?q=${a.lat},${a.lng}`} target="_blank" rel="noreferrer">
                  Open the rider&apos;s location in Maps
                </a>
              </p>
            ) : (
              <p className="muted">No location was available.</p>
            )}
            {a.order_id ? <p className="muted">On order {a.order_id.slice(0, 8)}</p> : null}
            {a.resolved_at ? (
              <p>
                Closed {when(a.resolved_at)}: {a.note}
              </p>
            ) : (
              <div className="actions">
                <input
                  aria-label="What was done"
                  placeholder="What was done, e.g. called rider, minor fall, safe"
                  value={notes[a.id] ?? ""}
                  onChange={(e) => setNotes((n) => ({ ...n, [a.id]: e.target.value }))}
                  maxLength={500}
                  style={{ flex: 1, minWidth: 260 }}
                />
                <button className="btn btn-primary" disabled={!notes[a.id]?.trim() || resolve.isPending} onClick={() => resolve.mutate(a)}>
                  Close alert
                </button>
              </div>
            )}
          </section>
        ))
      )}
    </>
  );
}

const emptyForm = () => ({ title: "", zoneId: "", trips: "8", bonus: "100", from: kolkataToday(), to: kolkataToday(), active: true });

function BonusesTab() {
  const { api } = useSession();
  const qc = useQueryClient();
  const zones = useZones();
  const [form, setForm] = useState(emptyForm);
  const [editing, setEditing] = useState<string | null>(null);
  const [problem, setProblem] = useState("");
  const list = useQuery({
    queryKey: ["incentives"],
    queryFn: async () => {
      const { data } = await api.dispatch.GET("/v1/dispatch/admin/incentives", { cache: "no-store" });
      if (!data) throw new Error("Could not load bonuses");
      return data.incentives;
    },
  });
  const save = useMutation({
    mutationFn: async (body: Exclude<ReturnType<typeof incentiveBody>, string>) => {
      const res = editing
        ? await api.dispatch.PUT("/v1/dispatch/admin/incentives/{id}", { params: { path: { id: editing } }, body })
        : await api.dispatch.POST("/v1/dispatch/admin/incentives", { body });
      if (!res.data) throw new Error((res.error as { error?: { message?: string } })?.error?.message ?? "Could not save");
      return res.data;
    },
    onSuccess: () => {
      setForm(emptyForm());
      setEditing(null);
    },
    onSettled: () => qc.invalidateQueries({ queryKey: ["incentives"] }),
  });
  const toggle = useMutation({
    mutationFn: async (i: Incentive) => {
      const { id, trips_done: _d, earned: _e, ...rest } = i;
      void _d;
      void _e;
      const { data } = await api.dispatch.PUT("/v1/dispatch/admin/incentives/{id}", {
        params: { path: { id } },
        body: { ...rest, zone_id: rest.zone_id ?? null, active: !i.active },
      });
      if (!data) throw new Error("Could not change it");
      return data;
    },
    // Optimistic on/off.
    onMutate: (i) => {
      const before = qc.getQueryData<Incentive[]>(["incentives"]);
      qc.setQueryData<Incentive[]>(["incentives"], (rows) => rows?.map((r) => (r.id === i.id ? { ...r, active: !r.active } : r)));
      return { before };
    },
    onError: (_e, _v, ctx) => qc.setQueryData(["incentives"], ctx?.before),
    onSettled: () => qc.invalidateQueries({ queryKey: ["incentives"] }),
  });
  function submit(e: FormEvent) {
    e.preventDefault();
    const body = incentiveBody(form);
    if (typeof body === "string") return setProblem(body);
    setProblem("");
    save.mutate(body);
  }
  const zoneName = (id?: string) => (id ? (zones.data?.find((z) => z.id === id)?.name ?? "One zone") : "All zones");
  const set = (k: keyof ReturnType<typeof emptyForm>) => (e: { target: { value: string } }) => setForm((f) => ({ ...f, [k]: e.target.value }));
  return (
    <>
      <p className="muted">
        Daily trip targets. A rider who delivers the number of trips in one day (India time) gets the bonus once that day, added to their pay and booked in the ledger.
      </p>
      <form className="panel" onSubmit={submit}>
        <h2>{editing ? "Change bonus" : "New bonus"}</h2>
        <ErrorNote error={save.error} />
        <div className="form-grid">
          <label className="field">
            <span>Title riders see</span>
            <input value={form.title} onChange={set("title")} placeholder="Lunch rush: 8 trips" maxLength={80} required />
          </label>
          <label className="field">
            <span>Zone</span>
            <select value={form.zoneId} onChange={set("zoneId")}>
              <option value="">All zones</option>
              {zones.data?.map((z) => (
                <option key={z.id} value={z.id}>
                  {z.name}
                </option>
              ))}
            </select>
          </label>
          <label className="field">
            <span>Trips in a day</span>
            <input inputMode="numeric" value={form.trips} onChange={set("trips")} required />
          </label>
          <label className="field">
            <span>Bonus</span>
            <span className="with-unit">
              <span className="unit">₹</span>
              <input inputMode="decimal" value={form.bonus} onChange={set("bonus")} required />
            </span>
          </label>
          <label className="field">
            <span>From</span>
            <input type="date" value={form.from} onChange={set("from")} required />
          </label>
          <label className="field">
            <span>Until</span>
            <input type="date" value={form.to} onChange={set("to")} required />
          </label>
        </div>
        {problem ? <p className="bad-text">{problem}</p> : null}
        <div className="actions">
          <button className="btn btn-primary" disabled={save.isPending}>
            {save.isPending ? "Saving…" : editing ? "Save changes" : "Add bonus"}
          </button>
          {editing ? (
            <button
              type="button"
              className="btn"
              onClick={() => {
                setEditing(null);
                setForm(emptyForm());
              }}
            >
              Cancel
            </button>
          ) : null}
        </div>
      </form>
      <ErrorNote error={list.error ?? toggle.error} />
      {(list.data ?? []).length === 0 && !list.isPending ? (
        <Empty>No bonuses yet.</Empty>
      ) : (
        <table className="grid">
          <thead>
            <tr>
              <th>Bonus</th>
              <th>Zone</th>
              <th className="num">Trips</th>
              <th className="num">Pays</th>
              <th>Dates</th>
              <th>Status</th>
              <th />
            </tr>
          </thead>
          <tbody>
            {list.data?.map((i) => (
              <tr key={i.id}>
                <td>{i.title}</td>
                <td>{zoneName(i.zone_id)}</td>
                <td className="num">{i.trips_target}</td>
                <td className="num">{rupees(i.bonus_paise)}</td>
                <td>
                  {i.starts_on === i.ends_on ? i.starts_on : `${i.starts_on} to ${i.ends_on}`}
                </td>
                <td>{i.active ? <Pill value="active" label="on" /> : <Pill value="disabled" label="off" />}</td>
                <td className="actions">
                  <button className="btn btn-small" onClick={() => toggle.mutate(i)}>
                    {i.active ? "Stop" : "Start"}
                  </button>
                  <button
                    className="btn btn-small"
                    onClick={() => {
                      setEditing(i.id);
                      setForm({ title: i.title, zoneId: i.zone_id ?? "", trips: String(i.trips_target), bonus: String(i.bonus_paise / 100), from: i.starts_on, to: i.ends_on, active: i.active });
                    }}
                  >
                    Change
                  </button>
                </td>
              </tr>
            ))}
          </tbody>
        </table>
      )}
    </>
  );
}
