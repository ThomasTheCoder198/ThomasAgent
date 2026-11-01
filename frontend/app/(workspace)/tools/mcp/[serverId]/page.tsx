import { getCurrentOrg } from "@/features/orgs/server";
import { NoOrgState } from "@/features/orgs/NoOrgState";
import { ServiceUnavailable } from "@/features/knowledge-bases/components/LoadFailure";
import { McpServerDetail } from "@/features/tools/mcp/McpServerDetail";
import { getMcpServer } from "@/features/tools/mcp/server";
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
  const { serverId } = await params,
    loaded = await getMcpServer(org.id, serverId);
  if (!loaded.ok) return <ServiceUnavailable requestId={loaded.requestId} />;
  return <McpServerDetail orgId={org.id} server={loaded.data} oauth={(await searchParams).oauth} />;
}
