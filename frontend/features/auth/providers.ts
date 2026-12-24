import "server-only";

import { serverFetch } from "@/lib/api/server";

import { AUTH_PATHS } from "./paths";
import type { AuthProviders } from "./types";

/** The Google button is optional, so a core that accepts the connection but never answers may not hold up the form. */
const AUTH_PROVIDERS_TIMEOUT_MS = 3000;

/**
 * Which sign-in methods core offers. The login page must work without it, so a failed or unanswered request hides the
 * optional Google button instead of breaking the admin form.
 */
export async function getAuthProviders(): Promise<AuthProviders> {
  try {
    const providers = await serverFetch<Partial<AuthProviders>>(AUTH_PATHS.providers, {
      signal: AbortSignal.timeout(AUTH_PROVIDERS_TIMEOUT_MS),
    });
    return { google: providers.google === true };
  } catch {
    return { google: false };
  }
}
