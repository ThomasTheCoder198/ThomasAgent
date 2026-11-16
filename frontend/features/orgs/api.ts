import type { Locale } from "@/i18n/config";
import { apiFetch, apiFetchPage } from "@/lib/api/client";
import { pageQuery, type FetchPage } from "@/lib/pagination";

import { ORG_PATHS, type Organization, type OrganizationInput } from "./contract";

export function createOrganization(input: OrganizationInput, locale: Locale): Promise<Organization> {
  return apiFetch(ORG_PATHS.orgs, { method: "POST", body: JSON.stringify(input), locale });
}

export function updateOrganization(
  id: string,
  input: Partial<OrganizationInput>,
  locale: Locale,
): Promise<Organization> {
  return apiFetch(ORG_PATHS.org(id), { method: "PATCH", body: JSON.stringify(input), locale });
}

/** Provisions again synchronously; resolves to the org's real state (ready, or failed with ragxErrorCode). */
export function retryOrganization(id: string, locale: Locale): Promise<Organization> {
  return apiFetch(ORG_PATHS.provision(id), { method: "POST", locale });
}

export function deleteOrganization(id: string, confirmName: string, locale: Locale): Promise<Organization> {
  const query = new URLSearchParams({ confirmName });
  return apiFetch(`${ORG_PATHS.org(id)}?${query}`, { method: "DELETE", locale });
}

/** One page of the org switcher; `q` searches by name. */
export const listOrganizationsPage =
  (locale: Locale, deleted = false): FetchPage<Organization> =>
  async (cursor, limit, q, signal) => {
    const { data, page } = await apiFetchPage<Organization[]>(
      `${ORG_PATHS.orgs}?${pageQuery(limit, cursor, q)}${deleted ? "&deleted=true" : ""}`,
      {
        locale,
        signal,
      },
    );
    return { data, page };
  };

export function restoreOrganization(id: string, locale: Locale): Promise<Organization> {
  return apiFetch(ORG_PATHS.restore(id), { method: "POST", locale });
}
