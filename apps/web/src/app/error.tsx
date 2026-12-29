"use client";

import * as Sentry from "@sentry/nextjs";
import { useEffect } from "react";

import { Retry } from "@/components/ui";

export default function ErrorPage({ error, reset }: { error: Error; reset: () => void }) {
  useEffect(() => {
    Sentry.captureException(error);
  }, [error]);
  return <Retry onRetry={reset} />;
}
