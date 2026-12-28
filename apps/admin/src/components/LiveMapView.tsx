"use client";

import "leaflet/dist/leaflet.css";

import type { LiveMap } from "@fd/api-client";
import type * as Leaflet from "leaflet";
import { useEffect, useRef } from "react";

import { config } from "@/lib/config";
import { COLORS } from "@/lib/live";

const KOLKATA: [number, number] = [22.56, 88.37];

/**
 * Riders online and open trips on one map (#30). Free riders are green, busy
 * ones orange; a trip's pickup is blue and its drop purple, joined by a line,
 * and red while no rider has taken it. Leaflet loads in the browser only.
 */
export function LiveMapView({ live, focus, onPick }: { live: LiveMap | undefined; focus?: string; onPick: (orderID: string) => void }) {
  const box = useRef<HTMLDivElement>(null);
  const map = useRef<Leaflet.Map | null>(null);
  const L = useRef<typeof Leaflet | null>(null);
  const layer = useRef<Leaflet.LayerGroup | null>(null);
  const pick = useRef(onPick);
  useEffect(() => {
    pick.current = onPick;
  });

  useEffect(() => {
    let gone = false;
    void import("leaflet").then((mod) => {
      if (gone || !box.current || map.current) return;
      L.current = mod;
      const m = mod.map(box.current).setView(KOLKATA, 12);
      mod.tileLayer(config.mapTileUrl, { attribution: config.mapAttribution, maxZoom: 19 }).addTo(m);
      layer.current = mod.layerGroup().addTo(m);
      map.current = m;
      draw();
    });
    return () => {
      gone = true;
      map.current?.remove();
      map.current = null;
    };
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, []);

  function draw() {
    const mod = L.current;
    const g = layer.current;
    if (!mod || !g || !live) return;
    g.clearLayers();
    for (const j of live.jobs) {
      const searching = j.status === "searching";
      const on = j.order_id === focus;
      mod
        .polyline(
          [
            [j.pickup_lat, j.pickup_lng],
            [j.drop_lat, j.drop_lng],
          ],
          { color: searching ? COLORS.searching : "#64748b", weight: on ? 4 : 2, dashArray: "6 6", opacity: on ? 1 : 0.6 },
        )
        .addTo(g);
      mod
        .circleMarker([j.pickup_lat, j.pickup_lng], { radius: on ? 10 : 7, color: searching ? COLORS.searching : COLORS.pickup, fillOpacity: 0.9 })
        .bindTooltip(`${j.code}: pickup${searching ? " (needs a rider)" : ""}`)
        .on("click", () => pick.current(j.order_id))
        .addTo(g);
      mod
        .circleMarker([j.drop_lat, j.drop_lng], { radius: on ? 8 : 5, color: COLORS.drop, fillOpacity: 0.9 })
        .bindTooltip(`${j.code}: drop`)
        .on("click", () => pick.current(j.order_id))
        .addTo(g);
    }
    for (const r of live.riders) {
      const busy = !!r.busy_order_id;
      const m = mod
        .circleMarker([r.lat, r.lng], { radius: 8, color: "#fff", weight: 2, fillColor: busy ? COLORS.busy : COLORS.free, fillOpacity: 1 })
        .bindTooltip(`${r.name} · ${r.vehicle}${busy ? " · on a trip" : " · free"}`)
        .addTo(g);
      if (r.busy_order_id) m.on("click", () => pick.current(r.busy_order_id!));
    }
  }

  useEffect(draw, [live, focus]);

  // Centre on a picked trip.
  useEffect(() => {
    const j = live?.jobs.find((x) => x.order_id === focus);
    if (j && map.current && L.current) {
      map.current.fitBounds(
        L.current.latLngBounds([
          [j.pickup_lat, j.pickup_lng],
          [j.drop_lat, j.drop_lng],
        ]),
        { padding: [60, 60], maxZoom: 15 },
      );
    }
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [focus]);

  return <div ref={box} className="live-map" role="application" aria-label="Map of riders and trips" />;
}
