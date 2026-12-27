import { useEffect, useRef, useState } from "react";
import { io } from "socket.io-client";

import { config } from "./config";
import { useSession } from "./session";

export type Push = { kind: "offers" } | { kind: "order"; order_id: string; status: string };

/**
 * One Socket.IO connection while logged in. The gateway puts it in this
 * rider's room, so new offers and changes to the rider's orders arrive at
 * once. Screens still poll slowly in case the socket drops.
 */
export function useRiderPushes(onPush: (p: Push) => void): { connected: boolean } {
  const signedIn = useSession((s) => s.tokens !== null);
  const [connected, setConnected] = useState(false);
  const handler = useRef(onPush);
  useEffect(() => {
    handler.current = onPush;
  }, [onPush]);

  useEffect(() => {
    if (!signedIn) return;
    const socket = io(config.realtimeUrl, {
      auth: (cb) => cb({ token: useSession.getState().tokens?.access_token ?? "" }),
      transports: ["websocket"],
    });
    socket.on("connect", () => setConnected(true));
    socket.on("disconnect", () => setConnected(false));
    socket.on("connect_error", () => setConnected(false));
    socket.on("offers:changed", () => handler.current({ kind: "offers" }));
    socket.on("order:updated", (u: { order_id: string; status: string }) =>
      handler.current({ kind: "order", order_id: u.order_id, status: u.status }),
    );
    return () => {
      socket.disconnect();
      setConnected(false);
    };
  }, [signedIn]);

  return { connected };
}
