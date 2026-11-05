import { randomUUID } from "node:crypto";

import { getTranslations } from "next-intl/server";

import { ServiceUnavailable } from "@/features/knowledge-bases/components/LoadFailure";
import { LoadFailure } from "@/features/knowledge-bases/components/LoadFailure";
import { NoOrgState } from "@/features/orgs/NoOrgState";
import { getCurrentOrg } from "@/features/orgs/server";
import { PageHeader } from "@/features/shell/PageHeader";
import { AppList } from "@/features/tools/components/AppList";
import { SourceTabs } from "@/features/tools/components/SourceTabs";
import { UploadAppButton } from "@/features/tools/components/UploadAppDialog";
import { ComposioPanel } from "@/features/tools/composio/ComposioPanel";
import { getComposioStatus } from "@/features/tools/composio/server";
import { toolsTabOf } from "@/features/tools/contract";
import { AddMcpServerDialog } from "@/features/tools/mcp/AddMcpServerDialog";
import { McpServerList } from "@/features/tools/mcp/McpServerList";

async function composioPane(orgId: string, renderKey: string) {
  const composio = await getComposioStatus(orgId);
  return composio.ok ? (
    <ComposioPanel key={orgId} orgId={orgId} settings={composio.data} renderKey={renderKey} />
  ) : (
    <LoadFailure message={composio.message} requestId={composio.requestId} />
  );
}

export default async function ToolsPage({ searchParams }: { searchParams: Promise<{ tab?: string }> }) {
  const { org, failed, requestId } = await getCurrentOrg();
  if (failed) return <ServiceUnavailable requestId={requestId} />;
  if (!org) return <NoOrgState />;
  const [t, { tab }] = await Promise.all([getTranslations("tools"), searchParams]);
  const active = toolsTabOf(tab);
  // A fresh key per render: after an upload, a delete or a refresh the router re-renders this page and the lists reload.
  const renderKey = randomUUID();
  const panes = {
    apps: <AppList key={renderKey} orgId={org.id} />,
    mcp: (
      <div className="space-y-4">
        <div className="flex justify-end">
          <AddMcpServerDialog orgId={org.id} />
        </div>
        <McpServerList key={renderKey} orgId={org.id} />
      </div>
    ),
    composio: active === "composio" ? await composioPane(org.id, renderKey) : null,
  };
  return (
    <div className="h-full overflow-y-auto">
      <PageHeader title={t("title")} body={t("subtitle")} actions={<UploadAppButton orgId={org.id} />} />
      <div className="mx-auto w-full max-w-5xl px-4 pb-16 md:px-6 lg:px-8">
        <SourceTabs active={active} panes={{ [active]: panes[active] }} />
      </div>
    </div>
  );
}
