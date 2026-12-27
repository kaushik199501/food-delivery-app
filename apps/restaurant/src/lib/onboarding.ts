import type { Application, ApplicationInput } from "@fd/api-client";

/**
 * The partner onboarding form: what each step holds, the same format checks
 * the server makes (so mistakes show before saving), and conversion between
 * the form's text boxes and the API.
 */

export const STEPS = ["outlet", "legal", "bank", "documents", "agreement"] as const;
export type Step = (typeof STEPS)[number];

export const DOC_KINDS = ["fssai_licence", "pan_card", "cancelled_cheque", "gst_certificate", "shop_photo"] as const;
export type DocKind = (typeof DOC_KINDS)[number];

export interface Form {
  outlet_name: string;
  contact_phone: string;
  address: string;
  area: string;
  lat: number | null;
  lng: number | null;
  cuisines: string; // comma-separated
  cost_for_two: string; // rupees
  is_pure_veg: boolean;
  fssai_number: string;
  pan: string;
  legal_name: string;
  gstin: string;
  bank_holder_name: string;
  bank_account_number: string;
  bank_account_confirm: string;
  bank_ifsc: string;
}

/** Field -> problem code; codes are explained by onb.err.<code>. */
export type Problems = Record<string, string>;

const STEP_FIELDS: Record<Step, string[]> = {
  outlet: ["outlet_name", "contact_phone", "address", "area", "location", "cuisines", "avg_cost_for_two_paise"],
  legal: ["fssai_number", "pan", "legal_name", "gstin"],
  bank: ["bank_holder_name", "bank_account_number", "bank_account_confirm", "bank_ifsc"],
  documents: DOC_KINDS.map((k) => `doc_${k}`),
  agreement: ["contract"],
};

/** The step a field (or server problem) belongs to. */
export function stepOf(field: string): Step {
  for (const s of STEPS) if (STEP_FIELDS[s].includes(field)) return s;
  return "outlet";
}

/** The first step with any of these problems, in form order. */
export function firstStep(fields: string[]): Step | null {
  for (const s of STEPS) if (fields.some((f) => stepOf(f) === s)) return s;
  return null;
}

export const compact = (s: string) => s.replace(/[\s-]/g, "").toUpperCase();

export function validGSTIN(g: string): boolean {
  if (!/^[0-9]{2}[A-Z]{5}[0-9]{4}[A-Z][1-9A-Z]Z[0-9A-Z]$/.test(g)) return false;
  const chars = "0123456789ABCDEFGHIJKLMNOPQRSTUVWXYZ";
  let sum = 0;
  for (let i = 0; i < 14; i++) {
    const p = chars.indexOf(g[i]!) * (i % 2 ? 2 : 1);
    sum += Math.floor(p / 36) + (p % 36);
  }
  return chars[(36 - (sum % 36)) % 36] === g[14];
}

export function validMobile(s: string): boolean {
  let d = s.replace(/\D/g, "");
  if (d.length === 12 && d.startsWith("91")) d = d.slice(2);
  else if (d.length === 11 && d.startsWith("0")) d = d.slice(1);
  return /^[6-9][0-9]{9}$/.test(d);
}

const splitCuisines = (s: string) => [...new Set(s.split(",").map((c) => c.trim()).filter(Boolean))];

/** Problems in one step. `required` also flags blanks (when moving on). */
export function checkStep(step: Step, f: Form, app: Application | undefined, required: boolean): Problems {
  const p: Problems = {};
  const need = (field: string, v: string | boolean | null) => {
    if (required && (v === "" || v === null || v === false)) p[field] = "required";
  };
  if (step === "outlet") {
    need("outlet_name", f.outlet_name.trim());
    need("contact_phone", f.contact_phone.trim());
    need("address", f.address.trim());
    need("area", f.area.trim());
    if (required && f.lat === null) p.location = "required";
    need("cuisines", f.cuisines.trim());
    need("avg_cost_for_two_paise", f.cost_for_two.trim());
    if (f.outlet_name.trim() && (f.outlet_name.trim().length < 2 || f.outlet_name.trim().length > 80)) p.outlet_name = "length";
    if (f.contact_phone.trim() && !validMobile(f.contact_phone)) p.contact_phone = "format";
    if (f.address.trim() && (f.address.trim().length < 10 || f.address.trim().length > 300)) p.address = "length";
    if (splitCuisines(f.cuisines).length > 6) p.cuisines = "too_many";
    const cost = Number(f.cost_for_two);
    if (f.cost_for_two.trim() && (!Number.isFinite(cost) || cost <= 0 || cost > 10000)) p.avg_cost_for_two_paise = "range";
  }
  if (step === "legal") {
    need("fssai_number", f.fssai_number.trim());
    need("pan", f.pan.trim());
    need("legal_name", f.legal_name.trim());
    const fssai = compact(f.fssai_number);
    const pan = compact(f.pan);
    const gstin = compact(f.gstin);
    if (fssai && !/^[12][0-9]{13}$/.test(fssai)) p.fssai_number = "format";
    if (pan && !/^[A-Z]{3}[ABCFGHLJPT][A-Z][0-9]{4}[A-Z]$/.test(pan)) p.pan = "format";
    if (gstin && !validGSTIN(gstin)) p.gstin = "format";
    else if (gstin && pan && gstin.slice(2, 12) !== pan) p.gstin = "pan_mismatch";
  }
  if (step === "bank") {
    need("bank_holder_name", f.bank_holder_name.trim());
    need("bank_ifsc", f.bank_ifsc.trim());
    const acct = compact(f.bank_account_number);
    const saved = !!app?.bank_account_last4;
    if (required && !acct && !saved) p.bank_account_number = "required";
    if (acct && !/^[0-9]{9,18}$/.test(acct)) p.bank_account_number = "format";
    else if (acct && compact(f.bank_account_confirm) !== acct) p.bank_account_confirm = "mismatch";
    if (f.bank_ifsc.trim() && !/^[A-Z]{4}0[A-Z0-9]{6}$/.test(compact(f.bank_ifsc))) p.bank_ifsc = "format";
  }
  if (step === "documents" && required && app) {
    for (const m of app.missing) if (m.startsWith("doc_")) p[m] = "required";
  }
  return p;
}

export function toForm(a: Application): Form {
  return {
    outlet_name: a.outlet_name,
    contact_phone: a.contact_phone.replace(/^\+91/, ""),
    address: a.address,
    area: a.area,
    lat: a.location?.lat ?? null,
    lng: a.location?.lng ?? null,
    cuisines: a.cuisines.join(", "),
    cost_for_two: a.avg_cost_for_two_paise ? String(a.avg_cost_for_two_paise / 100) : "",
    is_pure_veg: a.is_pure_veg,
    fssai_number: a.fssai_number,
    pan: a.pan,
    legal_name: a.legal_name,
    gstin: a.gstin,
    bank_holder_name: a.bank_holder_name,
    bank_account_number: "",
    bank_account_confirm: "",
    bank_ifsc: a.bank_ifsc,
  };
}

export function toInput(f: Form): ApplicationInput {
  const cost = Number(f.cost_for_two);
  return {
    outlet_name: f.outlet_name,
    contact_phone: f.contact_phone,
    address: f.address,
    area: f.area,
    location: f.lat !== null && f.lng !== null ? { lat: f.lat, lng: f.lng } : null,
    cuisines: splitCuisines(f.cuisines),
    avg_cost_for_two_paise: Number.isFinite(cost) && cost > 0 ? Math.round(cost * 100) : 0,
    is_pure_veg: f.is_pure_veg,
    fssai_number: f.fssai_number,
    pan: f.pan,
    legal_name: f.legal_name,
    gstin: f.gstin,
    bank_holder_name: f.bank_holder_name,
    bank_account_number: f.bank_account_number,
    bank_ifsc: f.bank_ifsc,
  };
}

/** Documents a partner must upload; GST certificate only with a GSTIN. */
export function requiredDocs(gstin: string): DocKind[] {
  const base: DocKind[] = ["fssai_licence", "pan_card", "cancelled_cheque"];
  return compact(gstin) ? [...base, "gst_certificate"] : base;
}

export const MAX_DOC_BYTES = 5 * 1024 * 1024;
export const DOC_TYPES = ["application/pdf", "image/jpeg", "image/png", "image/webp"];
