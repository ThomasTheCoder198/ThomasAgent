import { ArrowLeft } from "lucide-react";
import { getTranslations } from "next-intl/server";
import Link from "next/link";

import { Button } from "@/components/ui/Button";
import { JobsFailed } from "@/features/jobs/JobsFailed";
import { JobsView } from "@/features/jobs/JobsView";
import { loadDeadLetters } from "@/features/jobs/server";
import { CreateOrgButton } from "@/features/orgs/CreateOrgButton";
import { getCurrentOrg } from "@/features/orgs/server";
import { SETTINGS_ROUTE } from "@/features/settings/contract";
import { EmptyState } from "@/features/shell/EmptyState";
import { PageHeader } from "@/features/shell/PageHeader";
import { requireCan } from "@/lib/permissions/server";

/**
 * The current org's failed jobs (M4.2-5). Jobs belong to an org, so the org is the one picked in the sidebar
 * switcher, resolved like the other business pages; core re-checks it on every call.
 */
export default async function JobsPage() {
  const t = await getTranslations("jobs");
  const orgs = await getTranslations("orgs");
  const { org, failed, requestId } = await getCurrentOrg();
  if (org) await requireCan(org.id, "debug.read");
  const loaded = org ? await loadDeadLetters(org.id) : undefined;
  const header = (
    <PageHeader
      title={t("title")}
      body={t("subtitle")}
      actions={
        <Button asChild variant="outline">
          <Link href={SETTINGS_ROUTE}>
            <ArrowLeft aria-hidden />
            {t("backToSettings")}
          </Link>
        </Button>
      }
    />
  );
  let body = (
    <EmptyState level="h2" line="model" title={t("noOrgTitle")} body={t("noOrgBody")}>
      <CreateOrgButton label={orgs("new")} />
    </EmptyState>
  );
  if (failed) body = <JobsFailed requestId={requestId} />;
  else if (org && loaded) {
    body = loaded.ok ? (
      <JobsView key={org.id} orgId={org.id} initial={loaded.data} />
    ) : (
      <JobsFailed message={loaded.message} requestId={loaded.requestId} />
    );
  }
  return (
    <div className="h-full overflow-y-auto">
      {header}
      {body}
    </div>
  );
}
