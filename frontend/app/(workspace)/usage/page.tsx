import { getCurrentOrg, getOrganization } from "@/features/orgs/server";
import { notFound } from "next/navigation";

import { getAccess, requireCan } from "@/lib/permissions/server";
import { usageScopeFor } from "@/features/usage/scope";
import { loadUsage } from "@/features/usage/server";
import { rangeFromParams, utcToday } from "@/features/usage/usage-range";
import { UsageFailed } from "@/features/usage/UsageFailed";
import { UsageView } from "@/features/usage/UsageView";

type Scope = ReturnType<typeof usageScopeFor>;
type Org = { id: string; name: string };

/** The org the numbers are for: a member's own, or for the admin the one in the address (an unknown id means every org). */
async function selectedOrg(scoped: Scope, current: Org | null): Promise<Org | null> {
  if (scoped.kind === "locked") return scoped.selected;
  const requested = scoped.requestedOrgId;
  if (!requested) return null;
  return current && requested === current.id ? current : getOrganization(requested);
}

type Params = Record<string, string | string[] | undefined>;

const single = (value: string | string[] | undefined) => (typeof value === "string" ? value : undefined);

/**
 * Cost by UTC day, model and role. The range and the org filter are URL search params (`from`, `to`, `orgId`), so the
 * server reads the numbers for exactly what the address says. Usage is platform data: a failed org list only drops
 * the org filter, it does not stop the page.
 */
export default async function UsagePage({ searchParams }: { searchParams: Promise<Params> }) {
  const params = await searchParams;
  const today = utcToday(new Date());
  const range = rangeFromParams({ from: single(params.from), to: single(params.to) }, today);
  const { org } = await getCurrentOrg();
  // Usage is `usage.read`; a member that lacks it gets the 404 state like any page they cannot read.
  const access = org ? await requireCan(org.id, "usage.read") : await getAccess(null);
  if (!org && !access.isPlatformAdmin) notFound();
  // Any org can be filtered to; an id core does not know means "every org".
  const selected = await selectedOrg(usageScopeFor(access, org, single(params.orgId)), org);
  const orgId = selected?.id ?? null;
  const summary = await loadUsage(range, orgId);
  const scope = {
    range,
    today,
    org: org ? { id: org.id, name: org.name } : null,
    selected: selected ? { id: selected.id, name: selected.name } : null,
    orgId,
  };
  if (!summary.ok) {
    return (
      <UsageFailed
        message={summary.message}
        requestId={summary.requestId}
        refused={summary.refused}
        {...scope}
      />
    );
  }
  return <UsageView summary={summary.data} {...scope} />;
}
