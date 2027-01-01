/** Where to deliver, as remembered between pages. addressId is set for a saved address. */
export type Spot = { lat: number; lng: number; label: string; addressId?: string };

/** Used until the visitor tells us where they are, so the site is never empty. */
export const DEFAULT_SPOT: Spot = { lat: 22.5535, lng: 88.352, label: "Park Street, Kolkata" };

/** Reads the spot cookie; anything malformed counts as "not chosen yet". */
export function parseSpot(raw: string | undefined): Spot | null {
  if (!raw) return null;
  try {
    const v = JSON.parse(raw) as Partial<Spot> | null;
    if (!v || typeof v.lat !== "number" || typeof v.lng !== "number" || typeof v.label !== "string") return null;
    if (!(Math.abs(v.lat) <= 90 && Math.abs(v.lng) <= 180)) return null;
    return { lat: v.lat, lng: v.lng, label: v.label.slice(0, 120), ...(typeof v.addressId === "string" ? { addressId: v.addressId } : {}) };
  } catch {
    return null;
  }
}

type Names = Record<"en" | "bn" | "hi", string>;

/** Shortcuts for people who don't share their location. */
export const AREAS: { lat: number; lng: number; name: Names }[] = [
  { lat: 22.5535, lng: 88.352, name: { en: "Park Street", bn: "পার্ক স্ট্রিট", hi: "पार्क स्ट्रीट" } },
  { lat: 22.527, lng: 88.365, name: { en: "Ballygunge", bn: "বালিগঞ্জ", hi: "बालीगंज" } },
  { lat: 22.5195, lng: 88.366, name: { en: "Gariahat", bn: "গড়িয়াহাট", hi: "गरियाहाट" } },
  { lat: 22.4989, lng: 88.3714, name: { en: "Jadavpur", bn: "যাদবপুর", hi: "जादवपुर" } },
  { lat: 22.5867, lng: 88.4171, name: { en: "Salt Lake", bn: "সল্টলেক", hi: "सॉल्ट लेक" } },
  { lat: 22.5765, lng: 88.4315, name: { en: "Sector V", bn: "সেক্টর ফাইভ", hi: "सेक्टर फाइव" } },
  { lat: 22.5809, lng: 88.4597, name: { en: "New Town", bn: "নিউ টাউন", hi: "न्यू टाउन" } },
  { lat: 22.6011, lng: 88.3731, name: { en: "Shyambazar", bn: "শ্যামবাজার", hi: "श्यामबाज़ार" } },
];
