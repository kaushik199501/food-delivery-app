import type { Api, Favourite, FavouriteList, FavouritesPage } from "@fd/api-client";

/** What can carry a heart. */
export type SavedKind = "restaurant" | "dish";
/** What the customer saved, plus a quick answer to "is the heart filled?". */
export type Saved = FavouritesPage & { hearts: Record<string, true> };

const key = (kind: SavedKind, id: string) => `${kind}:${id}`;
const keyOf = (f: Favourite) => (f.dish ? key("dish", f.dish.id) : key("restaurant", f.restaurant.id));

export function withHearts(page: FavouritesPage): Saved {
  return { ...page, hearts: Object.fromEntries(page.favourites.map((f) => [keyOf(f), true as const])) };
}

/** Before the first load: a tap must still show at once. */
export const NOTHING_SAVED: Saved = { favourites: [], lists: [], hearts: {} };

export const isSaved = (s: Saved | undefined, kind: SavedKind, id: string): boolean => s?.hearts[key(kind, id)] === true;

/** The list right after a tap, before the server answers. A new favourite's card arrives with the next load. */
export function toggled(s: Saved, kind: SavedKind, id: string, on: boolean): Saved {
  const k = key(kind, id);
  const hearts = { ...s.hearts };
  if (on) hearts[k] = true;
  else delete hearts[k];
  return { ...s, hearts, favourites: on ? s.favourites : s.favourites.filter((f) => keyOf(f) !== k) };
}

/** A collection right after something was put in or taken out. */
export function listed(s: Saved, listId: string, favouriteId: string, on: boolean): Saved {
  return {
    ...s,
    lists: s.lists.map((l) => {
      if (l.id !== listId) return l;
      const rest = l.favourite_ids.filter((x) => x !== favouriteId);
      return { ...l, favourite_ids: on ? [favouriteId, ...rest] : rest };
    }),
  };
}

/** Favourites in one collection, or all of them. */
export function inList(s: Saved, list: FavouriteList | undefined): Favourite[] {
  if (!list) return s.favourites;
  const ids = new Set(list.favourite_ids);
  return s.favourites.filter((f) => ids.has(f.id));
}

/** Saved restaurants to show on the home screen: only ones that deliver here, open ones first. */
export function homeRow(s: Saved | undefined): Favourite["restaurant"][] {
  const open = (r: Favourite["restaurant"]) => Number(r.is_accepting_orders && r.open_now);
  return (s?.favourites ?? [])
    .filter((f) => f.delivers_here && !f.dish)
    .map((f) => f.restaurant)
    .sort((a, b) => open(b) - open(a))
    .slice(0, 10);
}

export async function setSaved(api: Api, kind: SavedKind, id: string, on: boolean): Promise<void> {
  const params = { params: { path: { id } } };
  const res =
    kind === "dish"
      ? on
        ? await api.catalog.PUT("/v1/favourites/dishes/{id}", params)
        : await api.catalog.DELETE("/v1/favourites/dishes/{id}", params)
      : on
        ? await api.catalog.PUT("/v1/favourites/restaurants/{id}", params)
        : await api.catalog.DELETE("/v1/favourites/restaurants/{id}", params);
  if (res.error) throw new Error("favourite");
}

export async function setListed(api: Api, listId: string, favouriteId: string, on: boolean): Promise<void> {
  const params = { params: { path: { id: listId, favouriteID: favouriteId } } };
  const res = on ? await api.catalog.PUT("/v1/favourites/lists/{id}/{favouriteID}", params) : await api.catalog.DELETE("/v1/favourites/lists/{id}/{favouriteID}", params);
  if (res.error) throw new Error("collection");
}

/** Creates a collection, or renames one when id is given. Says when the name is already used. */
export async function saveList(api: Api, name: string, id?: string): Promise<"ok" | "taken"> {
  const res = id
    ? await api.catalog.PUT("/v1/favourites/lists/{id}", { params: { path: { id } }, body: { name } })
    : await api.catalog.POST("/v1/favourites/lists", { body: { name } });
  if (!res.error) return "ok";
  if (res.response.status === 409) return "taken";
  throw new Error("collection");
}
