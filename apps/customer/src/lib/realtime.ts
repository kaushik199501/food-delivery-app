import { useEffect, useRef, useState } from "react";
import { io } from "socket.io-client";

import { config } from "./config";
import { useSession } from "./session";

export type RiderPing = { lat: number; lng: number; at: string };

/**
 * Follows one order live: joins its room with order:watch (the gateway checks
 * the customer may see it), calls onChange when the order changes and
 * onRider with each rider position. Rejoins after every reconnect.
 */
export function useOrderLive(
  orderId: string,
  handlers: { onChange: () => void; onRider: (p: RiderPing) => void },
  enabled = true,
): { connected: boolean } {
  const signedIn = useSession((s) => s.tokens !== null);
  const [connected, setConnected] = useState(false);
  const h = useRef(handlers);
  useEffect(() => {
    h.current = handlers;
  }, [handlers]);

  useEffect(() => {
    if (!signedIn || !enabled || !orderId) return;
    const socket = io(config.realtimeUrl, {
      auth: (cb) => cb({ token: useSession.getState().tokens?.access_token ?? "" }),
      transports: ["websocket"],
    });
    socket.on("connect", () => {
      socket.emit("order:watch", { order_id: orderId }, (ack: { ok: boolean }) => setConnected(ack?.ok === true));
      // Catch up on anything missed while disconnected.
      h.current.onChange();
    });
    socket.on("disconnect", () => setConnected(false));
    socket.on("connect_error", () => setConnected(false));
    socket.on("order:updated", (u: { order_id: string }) => {
      if (u.order_id === orderId) h.current.onChange();
    });
    socket.on("rider:location", (p: { order_id: string; lat: number; lng: number; at: string }) => {
      if (p.order_id === orderId) h.current.onRider({ lat: p.lat, lng: p.lng, at: p.at });
    });
    return () => {
      socket.disconnect();
      setConnected(false);
    };
  }, [signedIn, enabled, orderId]);

  return { connected };
}
