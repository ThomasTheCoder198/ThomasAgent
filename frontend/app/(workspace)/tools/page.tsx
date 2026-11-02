import { getTranslations } from "next-intl/server";
import { getCurrentOrg } from "@/features/orgs/server";
import { NoOrgState } from "@/features/orgs/NoOrgState";
import { ServiceUnavailable } from "@/features/knowledge-bases/components/LoadFailure";
import { PageHeader } from "@/features/shell/PageHeader";
import { listApps } from "@/features/tools/server";
import { AppList } from "@/features/tools/components/AppList";
import { UploadAppButton } from "@/features/tools/components/UploadAppDialog";
import { McpServerList } from "@/features/tools/mcp/McpServerList";
import { AddMcpServerDialog } from "@/features/tools/mcp/AddMcpServerDialog";
import { listMcpServers } from "@/features/tools/mcp/server";
import { LoadFailure } from "@/features/knowledge-bases/components/LoadFailure";
import { ComposioPanel } from "@/features/tools/composio/ComposioPanel";
import { getComposio } from "@/features/tools/composio/server";

export default async function ToolsPage() {
  const { org, failed, requestId } = await getCurrentOrg();
  if (failed) return <ServiceUnavailable requestId={requestId} />;
  if (!org) return <NoOrgState />;
  const [t, m, apps, servers, composio] = await Promise.all([
    getTranslations("tools"),
    getTranslations("mcp"),
    listApps(org.id),
    listMcpServers(org.id),
    getComposio(org.id),
  ]);
  return (
    <div className="h-full overflow-y-auto">
      <PageHeader title={t("title")} body={t("subtitle")} actions={<UploadAppButton orgId={org.id} />} />
      <div className="mx-auto w-full max-w-5xl px-4 pb-16 md:px-6 lg:px-8">
        <section className="border-border border-t py-6">
          <h2 className="mb-4 text-lg font-semibold">{m("apps")}</h2>
          {apps.ok ? (
            <AppList orgId={org.id} apps={apps.data} />
          ) : (
            <LoadFailure message={apps.message} requestId={apps.requestId} />
          )}
        </section>
        <section className="border-border border-t py-6">
          <div className="mb-4 flex flex-wrap items-center justify-between gap-4">
            <h2 className="text-lg font-semibold">{m("title")}</h2>
            <AddMcpServerDialog orgId={org.id} />
          </div>
          {servers.ok ? (
            <McpServerList servers={servers.data} />
          ) : (
            <LoadFailure message={servers.message} requestId={servers.requestId} />
          )}
        </section>
        <section className="border-border border-t py-6">
          {composio.ok ? (
            <ComposioPanel key={org.id} orgId={org.id} settings={composio.data} />
          ) : (
            <>
              <h2 className="mb-4 text-lg font-semibold">Composio</h2>
              <LoadFailure message={composio.message} requestId={composio.requestId} />
            </>
          )}
        </section>
      </div>
    </div>
  );
}
