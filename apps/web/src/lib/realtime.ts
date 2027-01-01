"use client";

import { useEffect, useRef, useState } from "react";
import type { Socket } from "socket.io-client";

import { config } from "./config";
import { useSession } from "./session";

/**
 * One Socket.IO connection while the component is mounted and someone is
 * signed in. The client library loads only on pages that need it.
 */
export function useSocket(enabled: boolean, setup: (s: Socket) => void): { connected: boolean } {
  const { session, signedIn } = useSession();
  const [connected, setConnected] = useState(false);
  const fn = useRef(setup);
  useEffect(() => {
    fn.current = setup;
  }, [setup]);
  const on = enabled && signedIn;

  useEffect(() => {
    if (!on) return;
    let socket: Socket | null = null;
    let gone = false;
    void import("socket.io-client").then(({ io }) => {
      if (gone) return;
      socket = io(config.realtimeUrl, {
        // Called on every (re)connect, so a refreshed token is picked up.
        auth: (cb) => cb({ token: session.current()?.access_token ?? "" }),
        transports: ["websocket", "polling"],
      });
      socket.on("connect", () => setConnected(true));
      socket.on("disconnect", () => setConnected(false));
      fn.current(socket);
    });
    return () => {
      gone = true;
      socket?.disconnect();
      setConnected(false);
    };
  }, [on, session]);

  return { connected };
}
