import { randomUUID } from "node:crypto";
import { getCurrentOrg } from "@/features/orgs/server";
import { NoOrgState } from "@/features/orgs/NoOrgState";
import { ServiceUnavailable } from "@/features/knowledge-bases/components/LoadFailure";
import { McpServerDetail } from "@/features/tools/mcp/McpServerDetail";
import { getMcpServerPage } from "@/features/tools/mcp/server";
import { requireCan } from "@/lib/permissions/server";
export default async function McpPage({
  params,
  searchParams,
}: {
  params: Promise<{ serverId: string }>;
  searchParams: Promise<{ oauth?: string }>;
}) {
  const { org, failed, requestId } = await getCurrentOrg();
  if (failed) return <ServiceUnavailable requestId={requestId} />;
  if (!org) return <NoOrgState />;
  await requireCan(org.id, "tools.read");
  const { serverId } = await params,
    loaded = await getMcpServerPage(org.id, serverId);
  if (!loaded.ok) return <ServiceUnavailable requestId={loaded.requestId} />;
  return (
    <McpServerDetail
      orgId={org.id}
      server={loaded.data}
      oauth={(await searchParams).oauth}
      renderKey={randomUUID()}
    />
  );
}
