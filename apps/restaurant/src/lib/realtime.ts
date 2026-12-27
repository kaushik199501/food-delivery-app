"use client";

import { useEffect, useRef, useState } from "react";
import { io, type Socket } from "socket.io-client";

import { config } from "./config";
import { useSession } from "./session";

export interface OrderUpdate {
  order_id: string;
  code: string;
  status: string;
  rider_id?: string;
  at: string;
}

/**
 * Keeps one Socket.IO connection open while logged in and calls onOrder for
 * every order:updated push (new orders, status changes, rider assigned).
 * The gateway puts the socket in this restaurant's room from the token.
 */
export function useOrderUpdates(onOrder: (u: OrderUpdate) => void): { connected: boolean } {
  const { session, tokens } = useSession();
  const [connected, setConnected] = useState(false);
  const handler = useRef(onOrder);
  useEffect(() => {
    handler.current = onOrder;
  }, [onOrder]);
  const loggedIn = tokens !== null;

  useEffect(() => {
    if (!loggedIn) return;
    const socket: Socket = io(config.realtimeUrl, {
      // Called on every (re)connect, so a refreshed token is picked up.
      auth: (cb) => cb({ token: session.current()?.access_token ?? "" }),
      transports: ["websocket", "polling"],
    });
    socket.on("connect", () => setConnected(true));
    socket.on("disconnect", () => setConnected(false));
    socket.on("connect_error", () => setConnected(false));
    socket.on("order:updated", (u: OrderUpdate) => handler.current(u));
    return () => {
      socket.disconnect();
      setConnected(false);
    };
  }, [loggedIn, session]);

  return { connected };
}
