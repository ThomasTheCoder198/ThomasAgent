import { notFound } from "next/navigation";
import { Suspense } from "react";
import { getTranslations } from "next-intl/server";

import { getMe } from "@/features/auth/session";
import { loadDeadLetters } from "@/features/jobs/server";
import { safeSectionRead, SettingsJobsSection } from "@/features/jobs/server-sections";
import { JobsLinkSkeleton } from "@/features/jobs/JobsLinkSkeleton";
import { getCurrentOrg } from "@/features/orgs/server";
import { SettingsTabs } from "@/features/settings/components/SettingsTabs";
import { getSettingsData } from "@/features/settings/server";
import { initialTabId, visibleTabs, type SettingsTabContext } from "@/features/settings/tabs";
import type { Loaded } from "@/lib/api/loaded";
import type { DeadLetterSourceList } from "@/lib/core/types";
import type { Access } from "@/lib/permissions/access";
import { getAccess } from "@/lib/permissions/server";

const ORG_SCOPE = "org";

type SearchParams = { tab?: string; scope?: string };

/** `deadLetters` is null without an org: there is nothing to count for, so no row. */
function jobsRow(deadLetters: Promise<Loaded<DeadLetterSourceList[]>> | null) {
  if (!deadLetters) return null;
  return (
    <Suspense fallback={<JobsLinkSkeleton />}>
      <SettingsJobsSection deadLetters={deadLetters} />
    </Suspense>
  );
}

type Org = { id: string; name: string } | null;

/** The platform admin's reads, started together; null data for everyone else, who makes no platform request. */
async function loadPlatform(access: Access, org: Org) {
  if (!access.isPlatformAdmin) return { models: null, jobsLink: null };
  const deadLetters = org ? safeSectionRead(loadDeadLetters(org.id)) : null;
  const models = await getSettingsData(org?.id ?? null, access);
  if (!models) notFound();
  return { models, jobsLink: jobsRow(deadLetters) };
}

/**
 * Settings: the tabs of `features/settings/tabs.tsx` the viewer may see. Platform data is read for the platform admin
 * only, so a member's page makes no platform request (RBAC C3). `?tab=` picks the tab and `?scope=org` still opens
 * the models tab on the org scope, resolved here like the other business pages (ruling C2-1).
 */
export default async function SettingsPage({ searchParams }: { searchParams?: Promise<SearchParams> } = {}) {
  const { org: current, failed } = await getCurrentOrg();
  const org = current ? { id: current.id, name: current.name } : null;
  const access = await getAccess(org?.id);
  const tabs = visibleTabs({ access, org });
  const params = (await searchParams) ?? {};
  const initialId = initialTabId(tabs, params);
  if (!initialId) notFound();

  const platform = await loadPlatform(access, org);
  const ctx: SettingsTabContext = {
    access,
    org,
    orgsFailed: failed,
    ...platform,
    // Their own row has no actions; the platform admin has no member row.
    selfEmail: access.isPlatformAdmin ? null : (await getMe()).user.email,
    scope: params.scope === ORG_SCOPE && org ? ORG_SCOPE : undefined,
  };
  const t = await getTranslations("settings");
  return (
    <SettingsTabs
      initialId={initialId}
      tabs={tabs.map((tab) => ({
        id: tab.id,
        label: t(tab.label),
        keepAlive: tab.keepAlive ?? false,
        panel: tab.render(ctx),
      }))}
    />
  );
}
