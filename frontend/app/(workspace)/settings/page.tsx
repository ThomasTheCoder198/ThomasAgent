import { Suspense } from "react";

import { loadDeadLetters } from "@/features/jobs/server";
import { safeSectionRead } from "@/features/jobs/server-sections";
import { SettingsModels } from "@/features/settings/components/SettingsModels";
import { getSettingsData } from "@/features/settings/server";
import { JobsLinkSkeleton } from "@/features/jobs/JobsLinkSkeleton";
import { SettingsJobsSection } from "@/features/jobs/server-sections";
import { getCurrentOrg } from "@/features/orgs/server";

/**
 * Two scope tabs (owner 2026-10-18): the platform default and the org picked in the sidebar switcher, resolved
 * here like the other business pages (ruling C2-1). Both are loaded together so the org tab can badge its overrides.
 */
export default async function SettingsPage() {
  const { org, failed } = await getCurrentOrg();
  const deadLetters = org ? safeSectionRead(loadDeadLetters(org.id)) : null;
  const dataPromise = getSettingsData(org?.id ?? null);
  const data = await dataPromise;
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
      {...data}
    />
  );
}
