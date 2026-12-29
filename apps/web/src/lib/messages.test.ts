import { readdirSync, readFileSync, statSync } from "node:fs";
import { join } from "node:path";

import { describe, expect, it } from "vitest";

import { MESSAGE_GROUPS } from "./messages";

function files(dir: string): string[] {
  return readdirSync(dir).flatMap((f) => {
    const p = join(dir, f);
    return statSync(p).isDirectory() ? files(p) : /\.tsx?$/.test(p) ? [p] : [];
  });
}

describe("page texts", () => {
  it("sends every group of texts the site and the shared rules use", () => {
    const root = join(import.meta.dirname, "..");
    const used = new Set<string>();
    for (const f of [...files(root), ...files(join(root, "../../../packages/customer-core/src"))]) {
      for (const m of readFileSync(f, "utf8").matchAll(/["'`]([a-z]+)\.[a-zA-Z0-9_.$]+(?:\{|["'`])/g)) used.add(m[1]!);
    }
    const all = new Set(Object.keys(JSON.parse(readFileSync(join(root, "../../../packages/i18n/src/locales/en.json"), "utf8"))).map((k) => k.split(".")[0]!));
    const missing = [...used].filter((g) => all.has(g) && !(MESSAGE_GROUPS as readonly string[]).includes(g));
    expect(missing).toEqual([]);
  });
});
