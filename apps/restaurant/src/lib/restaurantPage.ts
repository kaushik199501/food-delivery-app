import type { Api, RestaurantPage } from "@fd/api-client";

// The public restaurant page is sent with "Cache-Control: max-age=60" for
// customers. The kitchen must see its own changes at once, so skip the
// browser cache here.
export async function fetchRestaurantPage(api: Api, id: string): Promise<RestaurantPage> {
  const { data, error } = await api.catalog.GET("/v1/restaurants/{id}", { params: { path: { id } }, cache: "no-store" });
  if (error || !data) throw new Error("restaurant");
  return data;
}
