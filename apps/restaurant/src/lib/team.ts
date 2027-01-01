import type { Team, TeamRole, TeamRoleName } from "@fd/api-client";
import type { MessageKey } from "@fd/i18n";

export type { Team };

export const TEAM_ROLES: TeamRoleName[] = ["restaurant_staff", "restaurant_manager"];

export const ROLE_LABEL: Record<TeamRole["role"], MessageKey> = {
  restaurant_owner: "rest.role.owner",
  restaurant_manager: "rest.role.manager",
  restaurant_staff: "rest.role.kitchen",
};

/** The token sits after "#", so it never reaches a server log or a Referer header. */
export function inviteLink(origin: string, token: string): string {
  return `${origin}/invite#${token}`;
}

/** Somebody's roles after giving them this one at an outlet ("" takes the outlet away). */
export function setRole(roles: TeamRole[], restaurantId: string, role: TeamRoleName | ""): TeamRole[] {
  const rest = roles.filter((r) => r.restaurant_id !== restaurantId);
  return role ? [...rest, { restaurant_id: restaurantId, role }] : rest;
}
