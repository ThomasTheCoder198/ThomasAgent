import "server-only";

import {
  PROVIDER_PATHS,
  REGISTRY_PATHS,
  type Model,
  type Provider,
  type RoleAssignment,
} from "@/features/registry/types";
import { getBudgetStatus, getOrgBudgetStatus } from "@/features/budget/server";
import { loadModelsUntil } from "@/features/registry/server";
import { ApiError } from "@/lib/api/client";
import { serverFetchResult, type Loaded } from "@/lib/api/server";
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

/**
 * The model list the role rows read. Roles carry model ids only (no name or provider), so a role's model outside the
 * first page would look missing: pages are followed until every model a role uses is loaded.
 */
async function loadModelsFor(needed: ReadonlySet<string>): Promise<Loaded<Model[]>> {
  try {
    return { ok: true, data: await loadModelsUntil(needed) };
  } catch (err) {
    if (err instanceof ApiError) return { ok: false, message: err.message, requestId: err.requestId };
    throw err;
  }
}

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
