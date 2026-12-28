"use client";

import "leaflet/dist/leaflet.css";

import type { Zone } from "@fd/api-client";
import type * as Leaflet from "leaflet";
import { useEffect, useRef } from "react";

import { config } from "@/lib/config";

export type LngLat = [number, number];

type Props = {
  zones: Zone[];
  /** Points being drawn or edited; null when not drawing. */
  draft: LngLat[] | null;
  onDraftChange: (points: LngLat[]) => void;
  highlight?: string; // zone id
};

const KOLKATA: [number, number] = [22.56, 88.37]; // lat, lng

/**
 * The zones on a map. While drawing, a click adds a corner and corners can be
 * dragged. Leaflet is loaded in the browser only.
 */
export function ZoneMap({ zones, draft, onDraftChange, highlight }: Props) {
  const box = useRef<HTMLDivElement>(null);
  const map = useRef<Leaflet.Map | null>(null);
  const L = useRef<typeof Leaflet | null>(null);
  const zoneLayer = useRef<Leaflet.LayerGroup | null>(null);
  const draftLayer = useRef<Leaflet.LayerGroup | null>(null);
  // The latest callback and draft for Leaflet's own event handlers.
  const latest = useRef({ draft, onDraftChange });
  useEffect(() => {
    latest.current = { draft, onDraftChange };
  });

  useEffect(() => {
    let gone = false;
    void import("leaflet").then((mod) => {
      if (gone || !box.current || map.current) return;
      L.current = mod;
      const m = mod.map(box.current, { zoomControl: true }).setView(KOLKATA, 12);
      mod.tileLayer(config.mapTileUrl, { attribution: config.mapAttribution, maxZoom: 19 }).addTo(m);
      zoneLayer.current = mod.layerGroup().addTo(m);
      draftLayer.current = mod.layerGroup().addTo(m);
      m.on("click", (e: Leaflet.LeafletMouseEvent) => {
        const { draft: d, onDraftChange: cb } = latest.current;
        if (d) cb([...d, [round(e.latlng.lng), round(e.latlng.lat)]]);
      });
      map.current = m;
      drawZones();
      drawDraft();
    });
    return () => {
      gone = true;
      map.current?.remove();
      map.current = null;
    };
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, []);

  function drawZones() {
    const mod = L.current;
    if (!mod || !zoneLayer.current) return;
    zoneLayer.current.clearLayers();
    for (const z of zones) {
      const color = z.is_paused ? "#b45309" : z.id === highlight ? "#E23744" : "#2563eb";
      mod.polygon(z.polygon.map(([lng, lat]) => [lat, lng] as [number, number]), { color, weight: 2, fillOpacity: 0.12 })
        .bindTooltip(z.is_paused ? `${z.name} (paused)` : z.name)
        .addTo(zoneLayer.current);
    }
  }

  function drawDraft() {
    const mod = L.current;
    if (!mod || !draftLayer.current) return;
    draftLayer.current.clearLayers();
    if (!draft) return;
    const latlngs = draft.map(([lng, lat]) => [lat, lng] as [number, number]);
    if (latlngs.length >= 2) mod.polygon(latlngs, { color: "#E23744", weight: 3, dashArray: "6 4", fillOpacity: 0.08 }).addTo(draftLayer.current);
    draft.forEach(([lng, lat], i) => {
      const marker = mod
        .marker([lat, lng], {
          draggable: true,
          keyboard: true,
          title: `Corner ${i + 1}`,
          icon: mod.divIcon({ className: "zone-corner", html: `<span>${i + 1}</span>`, iconSize: [26, 26] }),
        })
        .addTo(draftLayer.current!);
      marker.on("dragend", () => {
        const p = marker.getLatLng();
        const next = [...latest.current.draft!];
        next[i] = [round(p.lng), round(p.lat)];
        latest.current.onDraftChange(next);
      });
    });
  }

  useEffect(drawZones, [zones, highlight]);
  useEffect(drawDraft, [draft]);

  // Zoom to a zone when it's picked for editing.
  useEffect(() => {
    const z = zones.find((x) => x.id === highlight);
    if (z && map.current && L.current) {
      map.current.fitBounds(L.current.latLngBounds(z.polygon.map(([lng, lat]) => [lat, lng] as [number, number])), { padding: [24, 24] });
    }
  }, [highlight, zones]);

  return <div ref={box} className="zone-map" role="application" aria-label="Map of delivery zones" />;
}

const round = (n: number) => Math.round(n * 1e6) / 1e6;
