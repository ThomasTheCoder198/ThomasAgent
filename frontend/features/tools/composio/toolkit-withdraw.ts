import type { Locale } from "@/i18n/config";
import { disconnectToolkit, getToolkitStatus } from "./api";

/**
 * Takes back a toolkit a Connect put on the org's list when no sign-in finished. Core's DELETE removes every account of
 * the toolkit, so it is only sent when the live state says there is none ("available"); a connected or re-auth account
 * is never touched. A failure is swallowed: core prunes such an entry itself once the connect link has expired.
 */
export async function withdrawIfUnconnected(orgId: string, slug: string, locale: Locale): Promise<void> {
  try {
    const status = await getToolkitStatus(orgId, slug, locale);
    if (status.state === "available") await disconnectToolkit(orgId, slug, locale);
  } catch {
    // The backend's own prune is the fallback.
  }
}

/** The same, when the watcher already knows the state is "available". */
export async function withdrawToolkit(orgId: string, slug: string, locale: Locale): Promise<void> {
  try {
    await disconnectToolkit(orgId, slug, locale);
  } catch {
    // The backend's own prune is the fallback.
  }
}
