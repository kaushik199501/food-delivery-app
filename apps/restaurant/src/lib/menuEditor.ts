import type { Allergen, DietTag, ItemInput, MenuItem } from "@fd/api-client";

/** Every allergen the catalog knows, in the order the form lists them. */
export const ALLERGENS: Allergen[] = ["gluten", "dairy", "nuts", "peanuts", "soy", "fish", "shellfish", "sesame", "mustard", "celery", "sulphites"];

/** Diets an owner can tick. High protein follows from the grams, so it isn't here. */
export const DIET_TAGS: DietTag[] = ["vegan", "jain", "no_onion_garlic", "low_oil"];

/** Prices are typed in rupees ("249" or "249.50") and sent in paise. */
export type SizeForm = { id?: string; name: string; price: string };
export type AddonForm = { id?: string; name: string; price: string; isVeg: boolean; isAvailable: boolean };
export type GroupForm = { id?: string; name: string; required: boolean; max: string; addons: AddonForm[] };
export type DishForm = {
  categoryId: string;
  name: string;
  description: string;
  price: string;
  isVeg: boolean;
  containsEgg: boolean;
  spice: number;
  allergens: Allergen[];
  calories: string;
  protein: string;
  diets: DietTag[];
  limitTime: boolean;
  from: string;
  until: string;
  sizes: SizeForm[];
  groups: GroupForm[];
};

export const rupees = (paise: number) => (paise % 100 === 0 ? String(paise / 100) : (paise / 100).toFixed(2));

/** "249", "249.5", "₹ 1,249.50" → paise; NaN when it isn't a price. */
export function toPaise(s: string): number {
  const clean = s.replace(/[₹,\s]/g, "");
  if (!/^\d+(\.\d{1,2})?$/.test(clean)) return NaN;
  return Math.round(Number(clean) * 100);
}

/** Blank means "not stated". */
const whole = (s: string) => (s.trim() ? Number(s) : null);
const wholeUpTo = (s: string, max: number) => !s.trim() || (/^\d+$/.test(s.trim()) && Number(s) <= max);

export function emptyDish(categoryId: string): DishForm {
  return { categoryId, name: "", description: "", price: "", isVeg: true, containsEgg: false, spice: 0, allergens: [], calories: "", protein: "", diets: [], limitTime: false, from: "07:00", until: "11:00", sizes: [], groups: [] };
}

export function fromItem(item: MenuItem, categoryId: string): DishForm {
  return {
    categoryId,
    name: item.name,
    description: item.description,
    price: rupees(item.price_paise),
    isVeg: item.is_veg,
    containsEgg: item.contains_egg,
    spice: item.spice_level,
    allergens: item.allergens,
    calories: item.calories === null ? "" : String(item.calories),
    protein: item.protein_g === null ? "" : String(item.protein_g),
    diets: item.diet_tags.filter((d) => DIET_TAGS.includes(d)),
    limitTime: !!item.serves,
    from: item.serves?.from ?? "07:00",
    until: item.serves?.until ?? "11:00",
    sizes: item.variants.map((v) => ({ id: v.id, name: v.name, price: rupees(v.price_paise) })),
    groups: item.addon_groups.map((g) => ({
      id: g.id,
      name: g.name,
      required: g.min > 0,
      max: String(g.max),
      addons: g.addons.map((a) => ({ id: a.id, name: a.name, price: rupees(a.price_paise), isVeg: a.is_veg, isAvailable: a.is_available })),
    })),
  };
}

/**
 * The form as the API wants it. Owners think in "required, pick up to N";
 * the API's min/max follow: required = at least one.
 */
export function toInput(f: DishForm): ItemInput {
  return {
    category_id: f.categoryId,
    name: f.name,
    description: f.description,
    price_paise: f.sizes.length ? 0 : toPaise(f.price) || 0,
    is_veg: f.isVeg,
    contains_egg: f.containsEgg,
    spice_level: f.spice,
    allergens: f.allergens,
    calories: whole(f.calories),
    protein_g: whole(f.protein),
    diet_tags: f.diets,
    serves: f.limitTime ? { from: f.from, until: f.until } : null,
    variants: f.sizes.map((s) => ({ ...(s.id ? { id: s.id } : {}), name: s.name, price_paise: toPaise(s.price) || 0 })),
    addon_groups: f.groups.map((g) => {
      const max = Math.max(1, Math.min(Number(g.max) || 1, g.addons.length || 1));
      return {
        ...(g.id ? { id: g.id } : {}),
        name: g.name,
        min: g.required ? 1 : 0,
        max,
        addons: g.addons.map((a) => ({ ...(a.id ? { id: a.id } : {}), name: a.name, price_paise: toPaise(a.price) || 0, is_veg: a.isVeg, is_available: a.isAvailable })),
      };
    }),
  };
}

/** Checks the browser can do before sending, keyed like the server's. */
export function localProblems(f: DishForm): Record<string, string> {
  const p: Record<string, string> = {};
  if (f.name.trim().length < 2) p.name = "length";
  if (f.sizes.length === 0 && !(toPaise(f.price) > 0)) p.price_paise = "range";
  if (f.sizes.length === 1) p.variants = "need_two";
  f.sizes.forEach((s, i) => {
    if (!s.name.trim()) p[`variants.${i}`] = "length";
    else if (!(toPaise(s.price) > 0)) p[`variants.${i}`] = "range";
  });
  f.groups.forEach((g, i) => {
    if (g.name.trim().length < 2) p[`addon_groups.${i}`] = "length";
    else if (g.addons.length === 0) p[`addon_groups.${i}`] = "addon_count";
    g.addons.forEach((a, j) => {
      if (!a.name.trim()) p[`addon_groups.${i}.addons.${j}`] = "length";
      else if (Number.isNaN(toPaise(a.price || "0"))) p[`addon_groups.${i}.addons.${j}`] = "range";
    });
  });
  if (!wholeUpTo(f.calories, 5000)) p.calories = "nutrition";
  if (!wholeUpTo(f.protein, 300)) p.protein_g = "nutrition";
  if (f.limitTime && (!f.from || !f.until || f.from === f.until)) p.serves = "format";
  return p;
}

/** Move one entry up (-1) or down (+1); returns a new array. */
export function move<T>(list: T[], index: number, dir: -1 | 1): T[] {
  const j = index + dir;
  if (j < 0 || j >= list.length) return list;
  const out = [...list];
  [out[index], out[j]] = [out[j]!, out[index]!];
  return out;
}
