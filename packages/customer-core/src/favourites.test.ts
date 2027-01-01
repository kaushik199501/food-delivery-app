import type { Favourite } from "@fd/api-client";
import { expect, test } from "vitest";

import { homeRow, inList, isSaved, listed, toggled, withHearts } from "./favourites";

const fav = (id: string, o: { dish?: string; here?: boolean; open?: boolean } = {}) =>
  ({
    id: `f-${o.dish ?? id}`,
    delivers_here: o.here ?? true,
    restaurant: { id, is_accepting_orders: true, open_now: o.open ?? true },
    ...(o.dish ? { dish: { id: o.dish } } : {}),
  }) as unknown as Favourite;

const page = withHearts({
  favourites: [fav("closed", { open: false }), fav("near"), fav("far", { here: false }), fav("near", { dish: "roll" })],
  lists: [{ id: "l", name: "Friday", favourite_ids: ["f-roll"] }],
});

test("hearts tell a dish from its restaurant", () => {
  expect(isSaved(page, "dish", "roll")).toBe(true);
  expect(isSaved(page, "restaurant", "roll")).toBe(false);
  expect(isSaved(undefined, "restaurant", "near")).toBe(false);
});

test("a tap changes the heart at once and leaves the old state alone for rollback", () => {
  const off = toggled(page, "restaurant", "near", false);
  expect(isSaved(off, "restaurant", "near")).toBe(false);
  expect(off.favourites.map((f) => f.id)).toEqual(["f-closed", "f-far", "f-roll"]);
  expect(isSaved(page, "restaurant", "near")).toBe(true);
  expect(isSaved(toggled(page, "dish", "new", true), "dish", "new")).toBe(true);
});

test("collections", () => {
  expect(inList(page, page.lists[0]).map((f) => f.id)).toEqual(["f-roll"]);
  expect(inList(page, undefined)).toHaveLength(4);
  const more = listed(listed(page, "l", "f-near", true), "l", "f-near", true);
  expect(more.lists[0]!.favourite_ids).toEqual(["f-near", "f-roll"]);
  expect(listed(more, "l", "f-roll", false).lists[0]!.favourite_ids).toEqual(["f-near"]);
});

test("home shows saved restaurants that deliver here, open first", () => {
  expect(homeRow(page).map((r) => r.id)).toEqual(["near", "closed"]);
  expect(homeRow(undefined)).toEqual([]);
});
