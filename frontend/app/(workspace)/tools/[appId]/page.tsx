import { randomUUID } from "node:crypto";
import { getCurrentOrg } from "@/features/orgs/server";
import { NoOrgState } from "@/features/orgs/NoOrgState";
import { ServiceUnavailable } from "@/features/knowledge-bases/components/LoadFailure";
import { getAppPage } from "@/features/tools/server";
import { AppDetail } from "@/features/tools/components/AppDetail";
import { env } from "@/lib/env";
import { requireCan } from "@/lib/permissions/server";
export default async function AppPage({ params }: { params: Promise<{ appId: string }> }) {
  const { org, failed, requestId } = await getCurrentOrg();
  if (failed) return <ServiceUnavailable requestId={requestId} />;
  if (!org) return <NoOrgState />;
  const access = await requireCan(org.id, "tools.read");
  const { appId } = await params,
    loaded = await getAppPage(org.id, appId, access);
  if (!loaded.ok) return <ServiceUnavailable requestId={loaded.requestId} />;
  return (
    <AppDetail
      orgId={org.id}
      {...loaded.data}
      publicCoreUrl={env.WEB_CORE_PUBLIC_URL}
      renderKey={randomUUID()}
    />
  );
}
