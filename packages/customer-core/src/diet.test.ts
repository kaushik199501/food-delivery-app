import { describe, expect, it } from "vitest";

import { dietFacts, dietParam, fitsAll, parseDiets, toggleDiet, usefulDiets } from "./diet";

const roti = { is_veg: true, calories: 120, protein_g: 4, diet_tags: ["vegan", "jain", "no_onion_garlic"] as ("vegan" | "jain" | "no_onion_garlic")[] };
const kebab = { is_veg: false, calories: 520, protein_g: 36, diet_tags: ["high_protein"] as "high_protein"[] };
const unknown = { is_veg: true, calories: null, protein_g: null, diet_tags: [] };

describe("diet filters", () => {
  it("needs every chosen filter to fit", () => {
    expect(fitsAll(roti, ["vegan", "light"])).toBe(true);
    expect(fitsAll(roti, ["vegan", "high_protein"])).toBe(false);
    expect(fitsAll(kebab, [])).toBe(true);
  });
  it("doesn't call a dish light when nobody stated its calories", () => {
    expect(fitsAll(unknown, ["light"])).toBe(false);
  });
  it("offers only filters that change the menu", () => {
    expect(usefulDiets([roti, kebab])).toEqual(["veg", "vegan", "jain", "no_onion_garlic", "high_protein", "light"]);
    expect(usefulDiets([roti])).toEqual([]);
  });
  it("reads and writes the address", () => {
    expect(dietParam(["light", "vegan"])).toBe("vegan,light");
    expect(parseDiets("light,keto,vegan")).toEqual(["vegan", "light"]);
    expect(parseDiets(null)).toEqual([]);
    expect(toggleDiet(["vegan"], "vegan")).toEqual([]);
  });
  it("describes a dish without repeating itself", () => {
    const t = (k: string, p?: Record<string, string | number>) => (p ? `${k}:${p.count}` : k);
    expect(dietFacts(t, roti)).toEqual(["diet.kcal:120", "diet.protein:4", "diet.vegan", "diet.jain"]);
    expect(dietFacts(t, unknown)).toEqual([]);
  });
});
