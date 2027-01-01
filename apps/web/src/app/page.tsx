import { Home } from "@/components/Home";
import { fetchHome, fetchOffers, fetchRestaurants, getSpot } from "@/lib/server";
import { DEFAULT_SPOT } from "@/lib/spot";

export const metadata = { alternates: { canonical: "/" } };

/** Hour of the day in Kolkata, for the greeting. */
const kolkataHour = () => Number(new Intl.DateTimeFormat("en-GB", { timeZone: "Asia/Kolkata", hour: "2-digit", hour12: false }).format(new Date()));

export default async function Page() {
  const spot = (await getSpot()) ?? DEFAULT_SPOT;
  const lat = Number(spot.lat.toFixed(3));
  const lng = Number(spot.lng.toFixed(3));
  const [feed, list, offers] = await Promise.all([fetchHome(lat, lng), fetchRestaurants(lat, lng), fetchOffers()]);
  return <Home at={{ lat, lng }} feed={feed} list={list} offers={offers} hour={kolkataHour() % 24} />;
}
