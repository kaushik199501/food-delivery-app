"use client";

import "leaflet/dist/leaflet.css";

import type * as Leaflet from "leaflet";
import { useEffect, useRef } from "react";

import { config } from "@/lib/config";

import { iconHtml } from "./icons";

type P = { lat: number; lng: number };

/** The restaurant, your door and the rider between them. The rider's pin moves; the map isn't redrawn. */
export function TrackMap({ restaurant, home, rider, label }: { restaurant: P; home: P | null; rider: P | null; label: string }) {
  const box = useRef<HTMLDivElement>(null);
  const riderPin = useRef<Leaflet.Marker | null>(null);
  const now = useRef(rider);
  const place = useRef<(p: P | null) => void>(() => undefined);

  useEffect(() => {
    let map: Leaflet.Map | null = null;
    let gone = false;
    void import("leaflet").then((L) => {
      if (gone || !box.current) return;
      const m = (map = L.map(box.current, { scrollWheelZoom: false }));
      const pin = (p: P, cls: string, icon: Parameters<typeof iconHtml>[0]) =>
        L.marker([p.lat, p.lng], { keyboard: false, icon: L.divIcon({ className: "", html: `<span class="pin ${cls}">${iconHtml(icon)}</span>`, iconSize: [38, 38], iconAnchor: [19, 19] }) }).addTo(m);
      L.tileLayer(config.mapTileUrl, { attribution: config.mapAttribution, maxZoom: 19 }).addTo(m);
      m.fitBounds(L.latLngBounds([restaurant, home, now.current].filter((p): p is P => !!p).map((p) => [p.lat, p.lng])), { padding: [44, 44], maxZoom: 16 });
      pin(restaurant, "", "pot");
      if (home) pin(home, "home", "home");
      place.current = (p) => {
        if (!p) return;
        if (riderPin.current) riderPin.current.setLatLng([p.lat, p.lng]);
        else riderPin.current = pin(p, "rider", "bike").setZIndexOffset(1000);
        if (!m.getBounds().contains([p.lat, p.lng])) m.panTo([p.lat, p.lng]);
      };
      place.current(now.current);
    });
    return () => {
      gone = true;
      riderPin.current = null;
      place.current = () => undefined;
      map?.remove();
    };
    // The two ends don't move during an order.
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [restaurant.lat, restaurant.lng, home?.lat, home?.lng]);

  useEffect(() => {
    now.current = rider;
    place.current(rider);
  }, [rider]);

  return <div ref={box} className="map" role="img" aria-label={label} />;
}
