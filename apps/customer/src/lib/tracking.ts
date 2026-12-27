// Pure helpers for the live tracking card. No map SDK yet (MapmyIndia keys
// come later), so the card shows a simple restaurant → rider → home strip with
// the distance and a time estimate, which is what people actually read.

export type Point = { lat: number; lng: number };

const EARTH_M = 6_371_000;
const rad = (d: number) => (d * Math.PI) / 180;

/** Great-circle distance in metres. */
export function distanceM(a: Point, b: Point): number {
  const dLat = rad(b.lat - a.lat);
  const dLng = rad(b.lng - a.lng);
  const h = Math.sin(dLat / 2) ** 2 + Math.cos(rad(a.lat)) * Math.cos(rad(b.lat)) * Math.sin(dLng / 2) ** 2;
  return 2 * EARTH_M * Math.asin(Math.sqrt(h));
}

/**
 * How far along the rider is between from and to, 0..1. Roads wind, so this
 * uses straight-line distance left to go, which never runs backwards on a
 * normal trip and is good enough for a progress strip.
 */
export function progress(from: Point, to: Point, rider: Point): number {
  const total = distanceM(from, to);
  if (total < 50) return 1;
  return Math.min(1, Math.max(0, 1 - distanceM(rider, to) / total));
}

/**
 * Minutes until the rider reaches a point: city riding at about 18 km/h on
 * roads ~1.3x longer than a straight line, rounded up, at least 1.
 */
export function etaMinutes(metres: number): number {
  const roadM = metres * 1.3;
  return Math.max(1, Math.ceil(roadM / (18_000 / 60)));
}
