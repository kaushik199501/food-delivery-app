// Which admin-panel pages each staff role sees (#30). This mirrors the
// server's rules (backend/internal/platform/auth/staff.go), which are what
// actually protect the data; the menu just hides what someone can't use.

export const STAFF_ROLES = ["admin", "staff_ops", "staff_support", "staff_catalog", "staff_finance", "staff_marketing"] as const;
export type StaffRoleName = (typeof STAFF_ROLES)[number];

export const ROLE_LABELS: Record<StaffRoleName, { label: string; hint: string }> = {
  admin: { label: "Admin", hint: "Everything, including settings, staff and the audit log" },
  staff_ops: { label: "Operations", hint: "Live map, orders, riders, zones and incidents" },
  staff_support: { label: "Support", hint: "Orders, refunds, complaints, reviews, chats and customers" },
  staff_catalog: { label: "Restaurants", hint: "Restaurants, sign-ups, menus and banners" },
  staff_finance: { label: "Finance", hint: "Payments, refunds, the ledger, payouts and rider cash" },
  staff_marketing: { label: "Marketing", hint: "Coupons, banners and offers" },
};

/** Pages and the staff roles (besides admin) that can open them. */
export const PAGE_ROLES: Record<string, StaffRoleName[]> = {
  "/orders": ["staff_ops", "staff_support", "staff_finance"],
  "/analytics": ["staff_ops", "staff_finance", "staff_marketing", "staff_catalog"],
  "/parties": ["staff_support", "staff_ops", "staff_finance"],
  "/live": ["staff_ops", "staff_support"],
  "/restaurants": ["staff_catalog", "staff_ops", "staff_support", "staff_marketing", "staff_finance"],
  "/alerts": ["staff_ops", "staff_catalog"],
  "/applications": ["staff_catalog"],
  "/zones": ["staff_ops", "staff_catalog", "staff_marketing"],
  "/banners": ["staff_marketing", "staff_catalog"],
  "/ads": ["staff_marketing", "staff_finance", "staff_support"],
  "/coupons": ["staff_marketing", "staff_support"],
  "/membership": ["staff_marketing", "staff_finance", "staff_support"],
  "/referrals": ["staff_marketing", "staff_finance", "staff_support"],
  "/gift-cards": ["staff_finance", "staff_support", "staff_marketing"],
  "/payments": ["staff_finance", "staff_support"],
  "/finance": ["staff_finance"],
  "/support": ["staff_support", "staff_finance", "staff_ops"],
  "/fraud": ["staff_support", "staff_ops", "staff_finance", "staff_marketing"],
  "/reviews": ["staff_support", "staff_catalog"],
  "/messages": ["staff_support", "staff_marketing"],
  "/riders": ["staff_ops", "staff_finance", "staff_support"],
  "/shifts": ["staff_ops", "staff_finance", "staff_support"],
  "/users": ["staff_support"],
  "/staff": [],
  "/audit": [],
  "/flags": [],
  "/breaches": [],
  "/settings": [],
};

type Role = { name: string };

/** Whether someone with these roles can open the page at href. */
export function canOpen(roles: Role[], href: string): boolean {
  if (roles.some((r) => r.name === "admin")) return true;
  const allowed = PAGE_ROLES[href] ?? [];
  return roles.some((r) => (allowed as string[]).includes(r.name));
}

/** Whether someone can do something that needs one of these roles (admin always can). */
export function hasAny(roles: Role[], ...need: StaffRoleName[]): boolean {
  return roles.some((r) => r.name === "admin" || (need as string[]).includes(r.name));
}

/** The first page someone can open, to land on after signing in. */
export function homeFor(roles: Role[], pages: string[]): string {
  return pages.find((p) => canOpen(roles, p)) ?? "/orders";
}
