"use client";

import { useState } from "react";

/** Shares text with the phone's share sheet where there is one, else copies it. */
export function useShare() {
  const [copied, setCopied] = useState(false);
  async function share(text: string) {
    try {
      if (navigator.share) await navigator.share({ text });
      else {
        await navigator.clipboard.writeText(text);
        setCopied(true);
      }
    } catch {
      /* they closed the share sheet */
    }
  }
  return { share, copied };
}
