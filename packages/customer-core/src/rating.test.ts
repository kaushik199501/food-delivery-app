import { describe, expect, it } from "vitest";

import { keepFitting, tagsFor, tipPaise, toggle } from "./rating";

const offered = ["tasty", "good_portion", "cold", "stale", "on_time", "late", "rude"];

describe("rating", () => {
  it("offers praise for good stars and problems for bad ones", () => {
    expect(tagsFor("food", 5, offered)).toEqual(["tasty", "good_portion"]);
    expect(tagsFor("food", 2, offered)).toEqual(["cold", "stale"]);
    expect(tagsFor("delivery", 3, offered)).toEqual(["late", "rude"]);
    expect(tagsFor("food", 0, offered)).toEqual([]);
  });

  it("keeps only tags that still fit", () => {
    expect(keepFitting(["tasty", "cold"], ["cold", "stale"])).toEqual(["cold"]);
    expect(toggle(["a"], "a")).toEqual([]);
    expect(toggle([], "a")).toEqual(["a"]);
  });

  it("reads a typed tip", () => {
    expect(tipPaise("40", 50000)).toBe(4000);
    expect(tipPaise("0", 50000)).toBeNull();
    expect(tipPaise("600", 50000)).toBeNull();
    expect(tipPaise("4.5", 50000)).toBeNull();
  });
});
