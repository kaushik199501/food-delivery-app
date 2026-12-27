"use client";

import type { Zone } from "@fd/api-client";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import dynamic from "next/dynamic";
import { useState } from "react";

import type { LngLat } from "@/components/ZoneMap";
import { ErrorNote, when } from "@/components/ui";
import { useSession } from "@/lib/session";

// Leaflet needs the browser.
const ZoneMap = dynamic(() => import("@/components/ZoneMap").then((m) => m.ZoneMap), { ssr: false });

type Draft = { id?: string; name: string; points: LngLat[] };

type DelayReason = "rain" | "demand" | "traffic" | "festival";
const DELAY_REASONS: { value: DelayReason; label: string }[] = [
  { value: "rain", label: "rain" },
  { value: "demand", label: "lots of orders" },
  { value: "traffic", label: "traffic" },
  { value: "festival", label: "festival" },
];

/** Delivery zones: draw where we deliver, slow or pause an area in bad weather. */
export default function ZonesPage() {
  const { api } = useSession();
  const qc = useQueryClient();
  const key = ["zones"];
  const zones = useQuery({
    queryKey: key,
    queryFn: async () => {
      const { data } = await api.catalog.GET("/v1/admin/zones");
      if (!data) throw new Error("Could not load zones");
      return data.zones;
    },
  });
  const [draft, setDraft] = useState<Draft | null>(null);
  const [pausing, setPausing] = useState<{ id: string; reason: string } | null>(null);

  const save = useMutation({
    mutationFn: async (d: Draft) => {
      const body = { name: d.name, polygon: d.points };
      const res = d.id
        ? await api.catalog.PUT("/v1/admin/zones/{id}", { params: { path: { id: d.id } }, body })
        : await api.catalog.POST("/v1/admin/zones", { body });
      if (res.error) throw new Error(res.error.error.message);
    },
    onSuccess: async () => {
      setDraft(null);
      await qc.invalidateQueries({ queryKey: key });
    },
  });

  // Optimistic: the badge flips at once and flips back if the server says no.
  const pause = useMutation({
    mutationFn: async ({ id, paused, reason }: { id: string; paused: boolean; reason: string }) => {
      const { error } = await api.catalog.PUT("/v1/admin/zones/{id}/pause", { params: { path: { id } }, body: { paused, reason } });
      if (error) throw new Error(error.error.message);
    },
    onMutate: async ({ id, paused, reason }) => {
      await qc.cancelQueries({ queryKey: key });
      const before = qc.getQueryData<Zone[]>(key);
      qc.setQueryData<Zone[]>(key, (zs) => zs?.map((z) => (z.id === id ? { ...z, is_paused: paused, pause_reason: paused ? reason : "" } : z)));
      setPausing(null);
      return { before };
    },
    onError: (_e, _v, ctx) => qc.setQueryData(key, ctx?.before),
    onSettled: () => qc.invalidateQueries({ queryKey: key }),
  });

  // Slower deliveries (rain, rush…): every ETA in the zone grows and customers see why.
  const delay = useMutation({
    mutationFn: async ({ id, minutes, reason }: { id: string; minutes: number; reason: DelayReason | "" }) => {
      const { error } = await api.catalog.PUT("/v1/admin/zones/{id}/delay", {
        params: { path: { id } },
        body: minutes ? { minutes, reason: reason as DelayReason } : { minutes: 0 },
      });
      if (error) throw new Error(error.error.message);
    },
    onMutate: async ({ id, minutes, reason }) => {
      await qc.cancelQueries({ queryKey: key });
      const before = qc.getQueryData<Zone[]>(key);
      qc.setQueryData<Zone[]>(key, (zs) => zs?.map((z) => (z.id === id ? { ...z, delay_minutes: minutes, delay_reason: minutes ? reason : "" } : z)));
      return { before };
    },
    onError: (_e, _v, ctx) => qc.setQueryData(key, ctx?.before),
    onSettled: () => qc.invalidateQueries({ queryKey: key }),
  });

  const remove = useMutation({
    mutationFn: async (id: string) => {
      const { error } = await api.catalog.DELETE("/v1/admin/zones/{id}", { params: { path: { id } } });
      if (error) throw new Error(error.error.message);
    },
    onSuccess: () => qc.invalidateQueries({ queryKey: key }),
  });

  const list = zones.data ?? [];
  const canSave = !!draft && draft.name.trim().length >= 2 && draft.points.length >= 3;

  return (
    <main>
      <h1>Delivery zones</h1>
      <p className="muted">
        Customers can order only from restaurants in the same zone as their address. With no zones, everything within the
        farthest-delivery distance is allowed. In rain or a rush, mark a zone slower: every delivery time there grows and
        customers see why. Pause a zone only when deliveries must stop (a strike, flooding); customers see your reason.
      </p>

      <div className="zones">
        <div>
          <ZoneMap
            zones={list.filter((z) => z.id !== draft?.id)}
            draft={draft?.points ?? null}
            onDraftChange={(points) => setDraft((d) => (d ? { ...d, points } : d))}
            highlight={draft?.id}
          />
          {draft ? (
            <div className="panel" style={{ marginTop: 12 }}>
              <p style={{ marginTop: 0 }}>
                <strong>{draft.id ? "Reshape the zone" : "Draw a new zone"}:</strong> click the map to add corners in order
                around the area; drag a corner to move it. {draft.points.length} corner{draft.points.length === 1 ? "" : "s"} so far.
              </p>
              <label className="field">
                <span>Zone name</span>
                <input value={draft.name} maxLength={60} placeholder="e.g. South Kolkata"
                  onChange={(e) => setDraft({ ...draft, name: e.target.value })} />
              </label>
              <div className="row">
                <button className="btn btn-primary" disabled={!canSave || save.isPending} onClick={() => save.mutate(draft)}>
                  {save.isPending ? "Saving…" : "Save zone"}
                </button>
                <button className="btn" disabled={!draft.points.length} onClick={() => setDraft({ ...draft, points: draft.points.slice(0, -1) })}>
                  Undo last corner
                </button>
                <button className="btn" onClick={() => setDraft({ ...draft, points: [] })}>Start over</button>
                <button className="btn" onClick={() => setDraft(null)}>Cancel</button>
              </div>
              {save.isError && <ErrorNote error={save.error} />}
            </div>
          ) : (
            <button className="btn btn-primary" style={{ marginTop: 12 }} onClick={() => setDraft({ name: "", points: [] })}>
              + Draw a new zone
            </button>
          )}
        </div>

        <div>
          {zones.isLoading && <p className="muted">Loading…</p>}
          {zones.isError && <ErrorNote error={zones.error} />}
          {!zones.isLoading && list.length === 0 && <p className="muted">No zones yet: we deliver anywhere within the distance limit.</p>}
          {(pause.isError || remove.isError || delay.isError) && <ErrorNote error={(pause.error ?? remove.error ?? delay.error)!} />}
          <ul className="zone-list">
            {list.map((z) => (
              <li key={z.id} className="panel">
                <div className="row" style={{ justifyContent: "space-between" }}>
                  <strong>{z.name}</strong>
                  <span className={z.is_paused ? "pill pill-warn" : "pill pill-ok"}>{z.is_paused ? "Paused" : "Taking orders"}</span>
                </div>
                {z.is_paused && <p style={{ margin: "6px 0" }}>Reason shown to customers: “{z.pause_reason}”</p>}
                <div className="row" style={{ margin: "6px 0" }}>
                  <label htmlFor={`delay-${z.id}`}>Deliveries</label>
                  <select
                    id={`delay-${z.id}`}
                    value={z.delay_reason}
                    onChange={(e) => {
                      const reason = e.target.value as DelayReason | "";
                      delay.mutate({ id: z.id, reason, minutes: reason ? z.delay_minutes || 15 : 0 });
                    }}
                  >
                    <option value="">On time</option>
                    {DELAY_REASONS.map((r) => (
                      <option key={r.value} value={r.value}>
                        Slower: {r.label}
                      </option>
                    ))}
                  </select>
                  {z.delay_reason ? (
                    <select
                      aria-label="Extra minutes"
                      value={z.delay_minutes}
                      onChange={(e) => delay.mutate({ id: z.id, reason: z.delay_reason as DelayReason, minutes: Number(e.target.value) })}
                    >
                      {[10, 15, 20, 30, 45].map((m) => (
                        <option key={m} value={m}>
                          +{m} min
                        </option>
                      ))}
                    </select>
                  ) : null}
                </div>
                <p className="muted" style={{ margin: "6px 0" }}>Changed {when(z.updated_at)}</p>
                {pausing?.id === z.id ? (
                  <form className="row" onSubmit={(e) => { e.preventDefault(); pause.mutate({ id: z.id, paused: true, reason: pausing.reason }); }}>
                    <input autoFocus value={pausing.reason} maxLength={120} placeholder="Why? e.g. Heavy rain" aria-label="Reason for pausing"
                      onChange={(e) => setPausing({ id: z.id, reason: e.target.value })} />
                    <button className="btn btn-danger" disabled={!pausing.reason.trim()}>Pause orders</button>
                    <button type="button" className="btn" onClick={() => setPausing(null)}>Cancel</button>
                  </form>
                ) : (
                  <div className="row">
                    {z.is_paused ? (
                      <button className="btn btn-primary" onClick={() => pause.mutate({ id: z.id, paused: false, reason: "" })}>Resume orders</button>
                    ) : (
                      <button className="btn btn-danger" onClick={() => setPausing({ id: z.id, reason: "" })}>Pause…</button>
                    )}
                    <button className="btn" onClick={() => setDraft({ id: z.id, name: z.name, points: z.polygon.slice(0, -1) as LngLat[] })}>
                      Edit shape
                    </button>
                    <button className="btn" onClick={() => { if (confirm(`Delete “${z.name}”? Customers there won't be able to order.`)) remove.mutate(z.id); }}>
                      Delete
                    </button>
                  </div>
                )}
              </li>
            ))}
          </ul>
        </div>
      </div>
    </main>
  );
}
