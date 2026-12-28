"use client";

import { createContext, useContext, type ReactNode } from "react";

export interface CurrentRestaurant {
  id: string;
  name: string;
  isOwner: boolean;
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
