import { Suspense } from "react";

import { IngestHealthSkeleton } from "@/features/jobs/IngestHealthSkeleton";
import { loadIngestSummary } from "@/features/jobs/server";
import { safeSectionRead } from "@/features/jobs/server-sections";
import { UsageIngestSection } from "@/features/jobs/server-sections";
import { getCurrentOrg } from "@/features/orgs/server";
import { loadUsage } from "@/features/usage/server";
import { rangeFromParams, utcToday } from "@/features/usage/usage-range";
import { UsageFailed } from "@/features/usage/UsageFailed";
import { UsageView } from "@/features/usage/UsageView";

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
  // Only the org picked in the sidebar switcher can be filtered to; any other id in the address means "every org".
  const orgId = org && single(params.orgId) === org.id ? org.id : null;
  const ingestSummary = org ? safeSectionRead(loadIngestSummary(org.id)) : null;
  const summaryPromise = loadUsage(range, orgId);
  const summary = await summaryPromise;
  const ingestSection =
    org && ingestSummary ? (
      <Suspense fallback={<IngestHealthSkeleton />}>
        <UsageIngestSection orgId={org.id} orgName={org.name} summary={ingestSummary} />
      </Suspense>
    ) : null;
  const scope = { range, today, org: org ? { id: org.id, name: org.name } : null, orgId };
  if (!summary.ok) {
    return (
      <>
        <UsageFailed
          message={summary.message}
          requestId={summary.requestId}
          refused={summary.refused}
          {...scope}
        />
        {ingestSection}
      </>
    );
  }
  return <UsageView summary={summary.data} ingestSection={ingestSection} {...scope} />;
}
