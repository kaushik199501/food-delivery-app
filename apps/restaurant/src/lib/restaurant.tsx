"use client";

import { createContext, useContext, type ReactNode } from "react";

export interface Outlet {
  id: string;
  /** Empty until its page has loaded. */
  name: string;
  isOwner: boolean;
  /** Owner or manager. */
  isManager: boolean;
}

export interface CurrentRestaurant extends Outlet {
  /** Every outlet this login works at, the current one included. */
  outlets: Outlet[];
}

const Ctx = createContext<CurrentRestaurant | null>(null);

export function RestaurantProvider({ value, children }: { value: CurrentRestaurant; children: ReactNode }) {
  return <Ctx.Provider value={value}>{children}</Ctx.Provider>;
}

export function useRestaurant(): CurrentRestaurant {
  const v = useContext(Ctx);
  if (!v) throw new Error("useRestaurant outside RestaurantProvider");
  return v;
}
