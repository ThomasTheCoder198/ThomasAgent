import "server-only";

import { cookies, headers } from "next/headers";

import { serverFetchOptional, serverFetchPage, serverFetchResult, type Loaded } from "@/lib/api/server";
import { PAGE_SIZE, pageQuery } from "@/lib/pagination";
import { ApiError } from "@/lib/api/client";
import { pathFromHeaders } from "@/lib/request-path";

import { CURRENT_ORG_COOKIE, ORG_PATHS, type Organization } from "./contract";
import { orgIdFromPath, resolveCurrentOrg } from "./current";

export function listOrganizations(): Promise<Loaded<Organization[]>> {
  return serverFetchResult<Organization[]>(ORG_PATHS.orgs);
}

/** The switcher's first page: 5 orgs and the cursor of the rest, which the menu loads as it scrolls. */
async function listOrganizationsFirstPage(): Promise<
  Loaded<{ orgs: Organization[]; nextCursor: string | null }>
> {
  try {
    const { data, page } = await serverFetchPage<Organization[]>(
      `${ORG_PATHS.orgs}?${pageQuery(PAGE_SIZE.orgSwitcher, null)}`,
    );
    return { ok: true, data: { orgs: data, nextCursor: page.cursor } };
  } catch (err) {
    if (err instanceof ApiError) return { ok: false, message: err.message, requestId: err.requestId };
    throw err;
  }
}

/** null means core answered 404: the org does not exist (or is not an org id). Other failures throw. */
export function getOrganization(id: string): Promise<Organization | null> {
  return serverFetchOptional<Organization | null>(ORG_PATHS.org(id), null);
}

/** `failed` is a 5xx or an unreachable core (never "no org"); `requestId` is shown with the retry. */
export type CurrentOrg = {
  org: Organization | null;
  /** First page of the switcher list (not every org). */
  orgs: Organization[];
  /** Cursor of the switcher's next page; null when `orgs` is all of them. */
  orgsNext: string | null;
  failed: boolean;
  requestId?: string;
};

/**
 * The org the business pages (/chat, /agents, /settings) talk to (ruling C2-1): the one in the path, else the
 * last one viewed (cookie), else the first; the first two are read with GET /orgs/{id}, not searched in the list. Core re-checks the org on every request, so this only picks a default.
 */
export async function getCurrentOrg(): Promise<CurrentOrg> {
  const [loaded, jar, requestHeaders] = await Promise.all([
    listOrganizationsFirstPage(),
    cookies(),
    headers(),
  ]);
  if (!loaded.ok) return { org: null, orgs: [], orgsNext: null, failed: true, requestId: loaded.requestId };
  const pathOrgId = orgIdFromPath(pathFromHeaders(requestHeaders));
  const cookieOrgId = jar.get(CURRENT_ORG_COOKIE)?.value;
  // The list is one page, so an org past it is looked up by id; the list only decides the fallback (the first org).
  const candidates = [pathOrgId, cookieOrgId].filter(
    (id, i, all): id is string => !!id && all.indexOf(id) === i,
  );
  const found = await Promise.all(candidates.map((id) => serverFetchResult<Organization>(ORG_PATHS.org(id))));
  const picked = found.find(
    (result) => result.ok && !result.data.deletedAt && result.data.ragxStatus !== "deleting",
  );
  const org = picked?.ok ? picked.data : resolveCurrentOrg(loaded.data.orgs, null, null);
  return { org, orgs: loaded.data.orgs, orgsNext: loaded.data.nextCursor, failed: false };
}
