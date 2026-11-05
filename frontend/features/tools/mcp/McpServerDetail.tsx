"use client";
import { useEffect, useRef } from "react";
import { useTranslations } from "next-intl";
import { useRouter } from "next/navigation";
import { Tabs, TabsContent, TabsList, TabsTrigger } from "@/components/ui/Tabs";
import { DetailHeader } from "../components/DetailHeader";
import { useNotify } from "@/lib/useNotify";
import { ApiError } from "@/lib/api/client";
import { ErrorCode } from "@/lib/errors/codes.gen";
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
  useOAuthReturn(oauth);
  return (
    <div className="h-full overflow-y-auto">
      <DetailHeader
        back={t("back")}
        title={server.name}
        body={server.slug}
        actions={<DeleteMcpServerDialog orgId={orgId} server={server} />}
      />
      <div className="mx-auto w-full max-w-5xl px-4 pb-16 md:px-6 lg:px-8">
        <Tabs defaultValue={MCP_DETAIL_TABS[0]}>
          <TabsList>
            {MCP_DETAIL_TABS.map((tab) => (
              <TabsTrigger key={tab} value={tab}>
                {t(`tabs.${tab}`)}
              </TabsTrigger>
            ))}
          </TabsList>
          <TabsContent value="tools">
            <McpToolList key={renderKey} orgId={orgId} serverId={server.id} />
          </TabsContent>
          <TabsContent value="connection">
            <McpConnection orgId={orgId} server={server} />
          </TabsContent>
        </Tabs>
      </div>
    </div>
  );
}
