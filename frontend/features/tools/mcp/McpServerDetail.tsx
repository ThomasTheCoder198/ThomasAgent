"use client";
import { useEffect, useRef } from "react";
import { useTranslations } from "next-intl";
import { useRouter } from "next/navigation";
import { Tabs, TabsContent, TabsList, TabsTrigger } from "@/components/ui/Tabs";
import { DetailHeader } from "../components/DetailHeader";
import { useNotify } from "@/lib/useNotify";
import { ApiError } from "@/lib/api/client";
import { ErrorCode } from "@/lib/errors/codes.gen";
import { useCan } from "@/lib/permissions/useCan";
import { DeleteMcpServerDialog } from "./DeleteMcpServerDialog";
import { McpConnection } from "./McpConnection";
import { McpToolList } from "./McpToolList";
import { MCP_DETAIL_TABS } from "../contract";
import type { MCPServer } from "./types";
const OAUTH_ERROR_STATUS = 400;
function useOAuthReturn(oauth?: string) {
  const t = useTranslations("mcp"),
    router = useRouter(),
    notify = useNotify(),
    announced = useRef(false);
  useEffect(() => {
    if (announced.current || (oauth !== "ok" && oauth !== "error")) return;
    announced.current = true;
    if (oauth === "ok") notify.success(t("oauthOk"));
    else notify.error(new ApiError(ErrorCode.MCP_OAUTH_FAILED, t("oauthError"), OAUTH_ERROR_STATUS));
    const url = new URL(window.location.href);
    url.searchParams.delete("oauth");
    router.replace(url.pathname + url.search + url.hash, { scroll: false });
  }, [oauth, notify, t, router]);
}
export function McpServerDetail({
  orgId,
  server,
  oauth,
  renderKey,
}: {
  orgId: string;
  server: MCPServer;
  oauth?: string;
  /** Changes on every server render; remounts the tool list so a refresh or a test shows fresh tools. */
  renderKey: string;
}) {
  const t = useTranslations("mcp");
  // Connection holds test, refresh, secret and sign-in (`tools.update`); delete is `tools.delete`.
  const canUpdate = useCan("tools.update");
  const canDelete = useCan("tools.delete");
  const tabs = MCP_DETAIL_TABS.filter((tab) => tab !== "connection" || canUpdate);
  useOAuthReturn(oauth);
  return (
    <div className="h-full overflow-y-auto">
      <DetailHeader
        tab="mcp"
        title={server.name}
        body={server.slug}
        actions={canDelete ? <DeleteMcpServerDialog orgId={orgId} server={server} /> : undefined}
      />
      <div className="mx-auto w-full max-w-5xl px-4 pb-16 md:px-6 lg:px-8">
        <Tabs defaultValue={MCP_DETAIL_TABS[0]}>
          <TabsList>
            {tabs.map((tab) => (
              <TabsTrigger key={tab} value={tab}>
                {t(`tabs.${tab}`)}
              </TabsTrigger>
            ))}
          </TabsList>
          <TabsContent value="tools">
            <McpToolList key={renderKey} orgId={orgId} serverId={server.id} />
          </TabsContent>
          {canUpdate && (
            <TabsContent value="connection">
              <McpConnection orgId={orgId} server={server} />
            </TabsContent>
          )}
        </Tabs>
      </div>
    </div>
  );
}
