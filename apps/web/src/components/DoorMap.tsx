"use client";

import "leaflet/dist/leaflet.css";

import type * as Leaflet from "leaflet";
import { useEffect, useRef } from "react";

import { config } from "@/lib/config";

/** Move the map under a fixed pin, as in the app. `target` jumps the map there. */
export function DoorMap({ start, target, onMove, label }: { start: { lat: number; lng: number }; target: { lat: number; lng: number } | null; onMove: (lat: number, lng: number) => void; label: string }) {
  const box = useRef<HTMLDivElement>(null);
  const map = useRef<Leaflet.Map | null>(null);
  const cb = useRef(onMove);
  const first = useRef(start);
  useEffect(() => {
    cb.current = onMove;
  }, [onMove]);

  useEffect(() => {
    let gone = false;
    void import("leaflet").then((L) => {
      if (gone || !box.current) return;
      const m = L.map(box.current).setView([first.current.lat, first.current.lng], 17);
      L.tileLayer(config.mapTileUrl, { attribution: config.mapAttribution, maxZoom: 19 }).addTo(m);
      m.on("moveend", () => {
        const c = m.getCenter();
        cb.current(Number(c.lat.toFixed(6)), Number(c.lng.toFixed(6)));
      });
      map.current = m;
    });
    return () => {
      gone = true;
      map.current?.remove();
      map.current = null;
    };
  }, []);

  useEffect(() => {
    if (target) map.current?.setView([target.lat, target.lng], 18);
  }, [target]);

  return (
    <div className="map-wrap">
      <div ref={box} className="map" style={{ height: 230 }} role="application" aria-label={label} />
      <svg className="door-pin" width="40" height="40" viewBox="0 0 24 24" fill="currentColor" aria-hidden="true">
        <path d="M12 24s8-8.5 8-14.5a8 8 0 0 0-16 0C4 15.5 12 24 12 24Z" stroke="#fff" />
        <circle cx="12" cy="9.5" r="3" fill="#fff" />
      </svg>
    </div>
  );
}
