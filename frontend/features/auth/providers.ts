import "server-only";

import { serverFetch } from "@/lib/api/server";

import { AUTH_PATHS } from "./paths";
import type { AuthProviders } from "./types";

/**
 * Which sign-in methods core offers. The login page must work without it, so a failed request hides the optional
 * Google button instead of breaking the admin form.
 */
export async function getAuthProviders(): Promise<AuthProviders> {
  try {
    const providers = await serverFetch<Partial<AuthProviders>>(AUTH_PATHS.providers);
    return { google: providers.google === true };
  } catch {
    return { google: false };
  }
}
