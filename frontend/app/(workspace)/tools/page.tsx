import { getTranslations } from "next-intl/server";
import { getCurrentOrg } from "@/features/orgs/server";
import { NoOrgState } from "@/features/orgs/NoOrgState";
import { ServiceUnavailable } from "@/features/knowledge-bases/components/LoadFailure";
import { PageHeader } from "@/features/shell/PageHeader";
import { listApps } from "@/features/tools/server";
import { AppList } from "@/features/tools/components/AppList";
import { UploadAppButton } from "@/features/tools/components/UploadAppDialog";

export default async function ToolsPage() {
  const { org, failed, requestId } = await getCurrentOrg();
  if (failed) return <ServiceUnavailable requestId={requestId} />;
  if (!org) return <NoOrgState />;
  const [t, apps] = await Promise.all([getTranslations("tools"), listApps(org.id)]);
  if (!apps.ok) return <ServiceUnavailable requestId={apps.requestId} />;
  return (
    <div className="h-full overflow-y-auto">
      <PageHeader title={t("title")} body={t("subtitle")} actions={<UploadAppButton orgId={org.id} />} />
      <div className="mx-auto w-full max-w-5xl px-4 pb-16 md:px-6 lg:px-8">
        <AppList orgId={org.id} apps={apps.data} />
      </div>
    </div>
  );
}
