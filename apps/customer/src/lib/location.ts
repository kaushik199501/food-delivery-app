import * as Location from "expo-location";
import { useEffect, useState } from "react";

/** Park Street: used until the user shares their location, so the app is never empty. */
export const DEFAULT_SPOT = { lat: 22.5535, lng: 88.352, label: "Park Street, Kolkata" };

export type Spot = { lat: number; lng: number; label: string; fromDevice: boolean };

/** The customer's current spot. Asks for location once, falls back to Park Street. */
export function useDeliverySpot(): { spot: Spot; loading: boolean } {
  const [spot, setSpot] = useState<Spot>({ ...DEFAULT_SPOT, fromDevice: false });
  const [loading, setLoading] = useState(true);

  useEffect(() => {
    let cancelled = false;
    (async () => {
      try {
        const { status } = await Location.requestForegroundPermissionsAsync();
        if (status !== "granted") return;
        const pos =
          (await Location.getLastKnownPositionAsync({ maxAge: 5 * 60_000 })) ??
          (await Location.getCurrentPositionAsync({ accuracy: Location.Accuracy.Balanced }));
        let label = "";
        try {
          const [place] = await Location.reverseGeocodeAsync(pos.coords);
          label = [place?.name, place?.district ?? place?.subregion, place?.city].filter(Boolean).join(", ");
        } catch {
          // Reverse geocoding is a nicety; coordinates are what matter.
        }
        if (!cancelled) {
          setSpot({ lat: pos.coords.latitude, lng: pos.coords.longitude, label, fromDevice: true });
        }
      } finally {
        if (!cancelled) setLoading(false);
      }
    })();
    return () => {
      cancelled = true;
    };
  }, []);

  return { spot, loading };
}
