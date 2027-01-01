/**
 * Whether a flag is on. Until the flags have loaded (or if they can't be),
 * fallback decides; once loaded, a flag that doesn't exist is off.
 */
export function isOn(flags: Record<string, boolean> | null | undefined, key: string, fallback: boolean): boolean {
  if (!flags) return fallback;
  return flags[key] === true;
}
