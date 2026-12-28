import { useQueryClient } from "@tanstack/react-query";
import { Stack } from "expo-router";
import { useCallback } from "react";

import { useOutboxSync } from "@/lib/outbox";

export default function AppLayout() {
  const qc = useQueryClient();
  // Queued deliveries and call attempts go out as soon as the phone is back online.
  const onSent = useCallback(() => void qc.invalidateQueries(), [qc]);
  useOutboxSync(onSent);
  return <Stack screenOptions={{ headerShown: false }} />;
}
