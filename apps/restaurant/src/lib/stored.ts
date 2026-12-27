"use client";

import { useSyncExternalStore } from "react";

// A localStorage value as React state. The server render (and the first
// client render) sees null, so there is no hydration mismatch; writes in this
// tab and in other tabs both update every reader.
const EVENT = "fd:stored";

function subscribe(onChange: () => void): () => void {
  window.addEventListener("storage", onChange);
  window.addEventListener(EVENT, onChange);
  return () => {
    window.removeEventListener("storage", onChange);
    window.removeEventListener(EVENT, onChange);
  };
}

export function useStored(key: string): string | null {
  return useSyncExternalStore(
    subscribe,
    () => window.localStorage.getItem(key),
    () => null,
  );
}

export function setStored(key: string, value: string): void {
  window.localStorage.setItem(key, value);
  window.dispatchEvent(new Event(EVENT));
}
