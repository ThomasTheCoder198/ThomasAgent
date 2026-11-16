"use server";

import { cookies } from "next/headers";
import { redirect } from "next/navigation";

import { serverFetchResult } from "@/lib/api/server";

import {
  CURRENT_ORG_COOKIE,
  CURRENT_ORG_COOKIE_OPTIONS,
  NEW_CHAT_ROUTE,
  orgHome,
  ORG_PATHS,
  type Organization,
  type SwitchTarget,
} from "./contract";

export type SwitchOrgResult = { ok: false; requestId?: string };

/**
 * The org switcher's pick. The destination is chosen here from a closed set (never a client-supplied URL), and the
 * org is read from core first so a stale or deleted id cannot become the current org. Writing the cookie in an
 * action makes Next re-render the layouts, so the plate, the Recents and the chat page all follow the new org;
 * `redirect` then skips re-rendering the page the operator is leaving under the new org.
 */
export async function switchOrg(orgId: string, target: SwitchTarget): Promise<SwitchOrgResult> {
  const loaded = await serverFetchResult<Organization>(ORG_PATHS.org(orgId));
  if (!loaded.ok || loaded.data.deletedAt || loaded.data.ragxStatus === "deleting")
    return { ok: false, requestId: loaded.ok ? undefined : loaded.requestId };
  (await cookies()).set(CURRENT_ORG_COOKIE, loaded.data.id, CURRENT_ORG_COOKIE_OPTIONS);
  redirect(target === "knowledge-bases" ? orgHome(loaded.data.id) : NEW_CHAT_ROUTE);
}
