import type { Organization } from "./contract";

/**
 * Orgs the switcher has seen so far. The layout only carries the first page of orgs, so an org further down the
 * list (opened from the menu after a scroll) is not among the ids the server rendered; the live-org logic accepts
 * these as well. A UI memory only: core re-checks the org on every request.
 */
const known = new Map<string, Organization>();

export function rememberOrgs(orgs: readonly Organization[]) {
  for (const org of orgs) known.set(org.id, org);
}

export const knownOrg = (id: string): Organization | undefined => known.get(id);
