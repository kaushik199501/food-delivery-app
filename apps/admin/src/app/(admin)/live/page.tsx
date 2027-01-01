"use client";

import type { LiveJob } from "@fd/api-client";
import { useMutation, useQuery } from "@tanstack/react-query";
import dynamic from "next/dynamic";
import Link from "next/link";
import { useRouter, useSearchParams } from "next/navigation";
import { Suspense, useState } from "react";

import { ErrorNote, when } from "@/components/ui";
import { canReassign, COLORS, minutesSince, summarize } from "@/lib/live";
import { useSession } from "@/lib/session";

const LiveMapView = dynamic(() => import("@/components/LiveMapView").then((m) => m.LiveMapView), {
  ssr: false,
  loading: () => <div className="live-map" />,
});

/** Riders online and trips in progress, refreshed every 10 seconds (#30). */
export default function LivePage() {
  return (
    <Suspense fallback={<p className="muted">Loading…</p>}>
      <Live />
    </Suspense>
  );
}

function Live() {
  const { api } = useSession();
  const params = useSearchParams();
  const router = useRouter();
  const focus = params.get("order") ?? undefined;
  const live = useQuery({
    queryKey: ["live"],
    queryFn: async () => {
      const { data } = await api.dispatch.GET("/v1/dispatch/admin/live", { cache: "no-store" });
      if (!data) throw new Error("Could not load the live map");
      return data;
    },
    refetchInterval: 10_000,
  });
  const s = live.data ? summarize(live.data) : null;
  const pick = (id: string) => router.replace(`/live?order=${id}`, { scroll: false });
  const names = new Map(live.data?.riders.map((r) => [r.rider_id, r.name]));

  return (
    <main>
      <h1>Live map</h1>
      <div className="legend" aria-hidden="true">
        <span>
          <i className="dot" style={{ background: COLORS.free }} />
          Free rider
        </span>
        <span>
          <i className="dot" style={{ background: COLORS.busy }} />
          Rider on a trip
        </span>
        <span>
          <i className="dot" style={{ background: COLORS.searching }} />
          Trip needs a rider
        </span>
        <span>
          <i className="dot" style={{ background: COLORS.pickup }} />
          Pickup
        </span>
        <span>
          <i className="dot" style={{ background: COLORS.drop }} />
          Drop
        </span>
        {live.data && <span className="muted">Updated {when(live.data.at)}</span>}
      </div>
      <ErrorNote error={live.error} />
      <div className="live">
        <LiveMapView live={live.data} focus={focus} onPick={pick} />
        <aside>
          {s && (
            <>
              <p>
                <strong>{s.free.length}</strong> free · <strong>{s.busy.length}</strong> on a trip ·{" "}
                <strong className={s.searching.length ? "bad-text" : ""}>{s.searching.length}</strong> waiting for a rider
              </p>
              {s.searching.length > 0 && <h2>Waiting for a rider</h2>}
              <ul className="live-list">
                {s.searching.map((j) => (
                  <Trip key={j.order_id} j={j} focus={focus} pick={pick} rider={undefined} onDone={() => void live.refetch()} />
                ))}
              </ul>
              {s.onTrip.length > 0 && <h2>On the way</h2>}
              <ul className="live-list">
                {s.onTrip.map((j) => (
                  <Trip key={j.order_id} j={j} focus={focus} pick={pick} rider={j.rider_id ? names.get(j.rider_id) : undefined} onDone={() => void live.refetch()} />
                ))}
              </ul>
              {s.searching.length + s.onTrip.length === 0 && <p className="muted">No trips right now.</p>}
              {s.free.length > 0 && (
                <>
                  <h2>Free riders</h2>
                  <p className="muted">{s.free.map((r) => r.name).join(", ")}</p>
                </>
              )}
            </>
          )}
        </aside>
      </div>
    </main>
  );
}

function Trip({ j, focus, pick, rider, onDone }: { j: LiveJob; focus?: string; pick: (id: string) => void; rider?: string; onDone: () => void }) {
  const { api } = useSession();
  const [asking, setAsking] = useState(false);
  const [reason, setReason] = useState("");
  const move = useMutation({
    mutationFn: async () => {
      const { error } = await api.dispatch.POST("/v1/dispatch/admin/orders/{orderID}/reassign", {
        params: { path: { orderID: j.order_id } },
        body: { reason: reason.trim() },
      });
      if (error) throw new Error(error.error.message);
    },
    onSuccess: () => {
      setAsking(false);
      setReason("");
      onDone();
    },
  });
  const mins = minutesSince(j.created_at);
  return (
    <li className={j.order_id === focus ? "picked" : undefined}>
      <button className="link" onClick={() => pick(j.order_id)}>
        {j.code}
      </button>{" "}
      <span className="muted">
        {j.status === "searching"
          ? `waiting ${mins} min · round ${j.round}`
          : `${rider ?? "Rider"} · ${j.picked_up ? "has the food" : "going to the restaurant"}${j.shared ? " · 2 orders on this trip" : ""}`}
      </span>
      <div className="actions" style={{ marginTop: 4 }}>
        <Link className="btn btn-small" href={`/orders/${j.order_id}`}>
          Order
        </Link>
        {canReassign(j) && !asking && (
          <button className="btn btn-small" onClick={() => setAsking(true)}>
            Give to another rider
          </button>
        )}
      </div>
      {asking && (
        <form
          onSubmit={(e) => {
            e.preventDefault();
            move.mutate();
          }}
        >
          <div className="field">
            <label htmlFor={`why-${j.order_id}`}>Why</label>
            <input id={`why-${j.order_id}`} autoFocus value={reason} maxLength={200} onChange={(e) => setReason(e.target.value)} placeholder="e.g. Rider not moving" />
          </div>
          <ErrorNote error={move.error} />
          <div className="actions">
            <button className="btn btn-primary btn-small" disabled={!reason.trim() || move.isPending}>
              {move.isPending ? "Moving…" : "Move it"}
            </button>
            <button type="button" className="btn btn-small" onClick={() => setAsking(false)}>
              Cancel
            </button>
          </div>
        </form>
      )}
    </li>
  );
}
