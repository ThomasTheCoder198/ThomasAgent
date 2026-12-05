import { notFound } from "next/navigation";
import { Suspense } from "react";

import { loadDeadLetters } from "@/features/jobs/server";
import { safeSectionRead } from "@/features/jobs/server-sections";
import { SettingsModels } from "@/features/settings/components/SettingsModels";
import { getSettingsData } from "@/features/settings/server";
import { JobsLinkSkeleton } from "@/features/jobs/JobsLinkSkeleton";
import { SettingsJobsSection } from "@/features/jobs/server-sections";
import { getCurrentOrg } from "@/features/orgs/server";
import { MemberSettings } from "@/features/settings/components/MemberSettings";
import type { Loaded } from "@/lib/api/loaded";
import type { DeadLetterSourceList } from "@/lib/core/types";
import { canAccess, type Access } from "@/lib/permissions/access";
import { getMe } from "@/features/auth/session";
import { getAccess } from "@/lib/permissions/server";

const ORG_SCOPE = "org";

/** `?scope=org` opens the org tab, when there is an org. */
async function initialTabOf(searchParams: Promise<{ scope?: string }> | undefined, hasOrg: boolean) {
  const { scope } = (await searchParams) ?? {};
  return scope === ORG_SCOPE && hasOrg ? ORG_SCOPE : undefined;
}

function jobsRow(orgId: string | undefined, deadLetters: Promise<Loaded<DeadLetterSourceList[]>> | null) {
  if (!orgId || !deadLetters) return null;
  return (
    <Suspense fallback={<JobsLinkSkeleton />}>
      <SettingsJobsSection orgId={orgId} deadLetters={deadLetters} />
    </Suspense>
  );
}

async function memberSettings(org: { id: string } | null, access: Access) {
  if (!org || !canAccess(access, "members.read")) notFound();
  const { user } = await getMe();
  return <MemberSettings orgId={org.id} selfEmail={user.email} />;
}

/**
 * Two scope tabs (owner 2026-10-18): the platform default and the org picked in the sidebar switcher, resolved
 * here like the other business pages (ruling C2-1). Both are loaded together so the org tab can badge its overrides.
 */
export default async function SettingsPage({
  searchParams,
}: { searchParams?: Promise<{ scope?: string }> } = {}) {
  const { org, failed } = await getCurrentOrg();
  const access = await getAccess(org?.id);
  // A member sees the Members section of their org only; without `members.read` there is nothing here for them.
  if (!access.isPlatformAdmin) return memberSettings(org, access);
  const deadLetters = org ? safeSectionRead(loadDeadLetters(org.id)) : null;
  const data = await getSettingsData(org?.id ?? null, access);
  if (!data) notFound();
  const initialTab = await initialTabOf(searchParams, org !== null);
  const jobsLink = jobsRow(org?.id, deadLetters);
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
