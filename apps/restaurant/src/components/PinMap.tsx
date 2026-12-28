"use client";

import "leaflet/dist/leaflet.css";

import type * as Leaflet from "leaflet";
import { useEffect, useRef } from "react";

import { config } from "@/lib/config";

const KOLKATA: [number, number] = [22.56, 88.37];

/** Tap the map (or drag the pin) to mark the restaurant's door. */
export function PinMap({ lat, lng, onChange, label }: { lat: number | null; lng: number | null; onChange: (lat: number, lng: number) => void; label: string }) {
  const box = useRef<HTMLDivElement>(null);
  const map = useRef<Leaflet.Map | null>(null);
  const pin = useRef<Leaflet.Marker | null>(null);
  const L = useRef<typeof Leaflet | null>(null);
  const cb = useRef(onChange);
  useEffect(() => {
    cb.current = onChange;
  });

  const place = (la: number, ln: number) => {
    const mod = L.current;
    if (!mod || !map.current) return;
    if (!pin.current) {
      pin.current = mod
        .marker([la, ln], {
          draggable: true,
          icon: mod.divIcon({ className: "pin-icon", html: "<span></span>", iconSize: [28, 28], iconAnchor: [14, 28] }),
        })
        .addTo(map.current);
      pin.current.on("dragend", () => {
        const p = pin.current!.getLatLng();
        cb.current(round(p.lat), round(p.lng));
      });
    } else {
      pin.current.setLatLng([la, ln]);
    }
  };

  useEffect(() => {
    let gone = false;
    void import("leaflet").then((mod) => {
      if (gone || !box.current || map.current) return;
      L.current = mod;
      const start: [number, number] = lat !== null && lng !== null ? [lat, lng] : KOLKATA;
      const m = mod.map(box.current).setView(start, lat !== null ? 17 : 12);
      mod.tileLayer(config.mapTileUrl, { attribution: config.mapAttribution, maxZoom: 19 }).addTo(m);
      m.on("click", (e: Leaflet.LeafletMouseEvent) => cb.current(round(e.latlng.lat), round(e.latlng.lng)));
      map.current = m;
      if (lat !== null && lng !== null) place(lat, lng);
    });
    return () => {
      gone = true;
      map.current?.remove();
      map.current = null;
      pin.current = null;
    };
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, []);

  useEffect(() => {
    if (lat === null || lng === null || !map.current) return;
    place(lat, lng);
    if (!map.current.getBounds().contains([lat, lng]) || map.current.getZoom() < 15) map.current.setView([lat, lng], 17);
  }, [lat, lng]);

  return <div ref={box} className="pin-map" role="application" aria-label={label} />;
}

const round = (n: number) => Math.round(n * 1e6) / 1e6;
