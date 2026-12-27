import { createSessionRoutes } from "@fd/web-auth/server";

// Login, 2FA, refresh, logout and partner sign-up. The refresh token never reaches the page.
const session = createSessionRoutes({
  identityUrl: process.env.IDENTITY_URL ?? "http://localhost:8082",
  app: "restaurant",
  secure: process.env.SESSION_COOKIE_SECURE !== "false",
  // New restaurant partners sign up here (identity rate-limits it).
  partnerSignup: true,
});

export async function POST(req: Request, ctx: { params: Promise<{ action: string }> }) {
  const { action } = await ctx.params;
  return session.handle(req, action);
}
