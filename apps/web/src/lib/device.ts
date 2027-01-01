const KEY = "fd.device";

/**
 * A random id for this browser, made on first use. It only tells orders that
 * two accounts share a browser, so new-customer coupons work once (#53).
 * Null when storage is off (private windows): then nothing is checked.
 */
export function deviceId(): string | null {
  try {
    let id = localStorage.getItem(KEY);
    if (!id) {
      id = crypto.randomUUID();
      localStorage.setItem(KEY, id);
    }
    return id;
  } catch {
    return null;
  }
}
