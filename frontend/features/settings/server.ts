import "server-only";

import {
  PROVIDER_PATHS,
  REGISTRY_PATHS,
  type Model,
  type Provider,
  type RoleAssignment,
} from "@/features/registry/types";
import { getBudgetStatus, getOrgBudgetStatus } from "@/features/budget/server";
import { ApiError, type Page } from "@/lib/api/client";
import { serverFetchPage, serverFetchResult, type Loaded } from "@/lib/api/server";
import { pageQuery } from "@/lib/pagination";
import type { Access } from "@/lib/permissions/access";
import type { BudgetStatus, OrgBudgetStatus, OrgModelRole } from "@/lib/core/types";

import { ORG_ROLE_PATHS } from "./contract";

export type SettingsData = {
  providers: Loaded<Provider[]>;
  models: Loaded<Model[]>;
  platformRoles: Loaded<RoleAssignment[]>;
  /** The current org's roles, loaded with the rest so its tab can show an override count; null without an org. */
  orgRoles: Loaded<OrgModelRole[]> | null;
  /** The platform tab's Budget guard row (M4.1); platform-wide, so it loads whichever tab is shown. */
  budget: Loaded<BudgetStatus>;
  /** The org tab's Budget row (M6 6.2-5): the current org's own caps and spend; null without an org. */
  orgBudget: Loaded<OrgBudgetStatus> | null;
};

/** Models per request while looking for the ones the roles point at, and how many pages that may take (200 x 10). */
const RESOLVE_PAGE_LIMIT = 200;
const RESOLVE_MAX_PAGES = 10;

/**
 * The model list the role rows read. Roles carry model ids only (no name or provider) and core has no
 * GET /models/{id}, so a role's model outside the first page would look missing. The first page is followed by
 * cursor, bounded, until every model a role uses is loaded.
 */
async function loadModelsFor(needed: ReadonlySet<string>): Promise<Loaded<Model[]>> {
  try {
    const models: Model[] = [];
    let cursor: string | null = null;
    for (let page = 0; page < RESOLVE_MAX_PAGES; page++) {
      const result: { data: Model[]; page: Page } = await serverFetchPage<Model[]>(
        `${REGISTRY_PATHS.models}?${pageQuery(RESOLVE_PAGE_LIMIT, cursor)}`,
      );
      models.push(...result.data);
      cursor = result.page.cursor;
      if (cursor === null || hasAll(models, needed)) break;
    }
    return { ok: true, data: models };
  } catch (err) {
    if (err instanceof ApiError) return { ok: false, message: err.message, requestId: err.requestId };
    throw err;
  }
}

const hasAll = (models: readonly Model[], needed: ReadonlySet<string>) => {
  const found = new Set(models.map((m) => m.id));
  return [...needed].every((id) => found.has(id));
};

function addRoleIds(ids: Set<string>, roles: readonly OrgModelRole[]) {
  for (const r of roles) {
    if (r.modelId) ids.add(r.modelId);
    if (r.effectiveModelId) ids.add(r.effectiveModelId);
  }
}

function neededModelIds(platform: Loaded<RoleAssignment[]>, org: Loaded<OrgModelRole[]> | null): Set<string> {
  const ids = new Set<string>();
  if (platform.ok) for (const r of platform.data) ids.add(r.modelId);
  if (org?.ok) addRoleIds(ids, org.data);
  return ids;
}

/**
 * Everything on the page is platform data (providers, models, platform roles, the budget guard) or the org's roles
 * and budget, which only the admin reads (`platformAdmin` in core). A member gets `null` without a single request;
 * their Members section loads its own data.
 */
export async function getSettingsData(orgId: string | null, access: Access): Promise<SettingsData | null> {
  if (!access.isPlatformAdmin) return null;
  const [providers, platformRoles, orgRoles, budget, orgBudget] = await Promise.all([
    serverFetchResult<Provider[]>(PROVIDER_PATHS.providers),
    serverFetchResult<RoleAssignment[]>(REGISTRY_PATHS.roles),
    orgId ? serverFetchResult<OrgModelRole[]>(ORG_ROLE_PATHS.roles(orgId)) : Promise.resolve(null),
    getBudgetStatus(),
    orgId ? getOrgBudgetStatus(orgId) : Promise.resolve(null),
  ]);
  const models = await loadModelsFor(neededModelIds(platformRoles, orgRoles));
  return { providers, models, platformRoles, orgRoles, budget, orgBudget };
}
