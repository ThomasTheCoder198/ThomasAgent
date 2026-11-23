import { Suspense } from "react";

import { loadDeadLetters } from "@/features/jobs/server";
import { safeSectionRead } from "@/features/jobs/server-sections";
import { SettingsModels } from "@/features/settings/components/SettingsModels";
import { getSettingsData } from "@/features/settings/server";
import { JobsLinkSkeleton } from "@/features/jobs/JobsLinkSkeleton";
import { SettingsJobsSection } from "@/features/jobs/server-sections";
import { getCurrentOrg } from "@/features/orgs/server";

const ORG_SCOPE = "org";

/** A link to an org row (`/settings?scope=org#google-drive`) opens the org tab, when there is an org. */
async function initialTabOf(searchParams: Promise<{ scope?: string }> | undefined, hasOrg: boolean) {
  const { scope } = (await searchParams) ?? {};
  return scope === ORG_SCOPE && hasOrg ? ORG_SCOPE : undefined;
}

/**
 * Two scope tabs (owner 2026-10-18): the platform default and the org picked in the sidebar switcher, resolved
 * here like the other business pages (ruling C2-1). Both are loaded together so the org tab can badge its overrides.
 */
export default async function SettingsPage({
  searchParams,
}: { searchParams?: Promise<{ scope?: string }> } = {}) {
  const { org, failed } = await getCurrentOrg();
  const deadLetters = org ? safeSectionRead(loadDeadLetters(org.id)) : null;
  const dataPromise = getSettingsData(org?.id ?? null);
  const data = await dataPromise;
  const initialTab = await initialTabOf(searchParams, org !== null);
  const jobsLink =
    org && deadLetters ? (
      <Suspense fallback={<JobsLinkSkeleton />}>
        <SettingsJobsSection orgId={org.id} deadLetters={deadLetters} />
      </Suspense>
    ) : null;
  return (
    <SettingsModels
      org={org ? { id: org.id, name: org.name } : null}
      orgsFailed={failed}
      jobsLink={jobsLink}
      initialTab={initialTab}
      {...data}
    />
  );
}
