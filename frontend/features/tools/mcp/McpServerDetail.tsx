"use client";
import Link from "next/link";
import { useEffect, useRef } from "react";
import { useTranslations } from "next-intl";
import { useRouter } from "next/navigation";
import { PageHeader } from "@/features/shell/PageHeader";
import { useNotify } from "@/lib/useNotify";
import { ApiError } from "@/lib/api/client";
import { ErrorCode } from "@/lib/errors/codes.gen";
import { DeleteMcpServerDialog } from "./DeleteMcpServerDialog";
import { McpConnection } from "./McpConnection";
import { McpToolList } from "./McpToolList";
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
}: {
  orgId: string;
  server: MCPServer;
  oauth?: string;
}) {
  const t = useTranslations("mcp");
  useOAuthReturn(oauth);
  return (
    <div className="h-full overflow-y-auto">
      <div className="mx-auto max-w-5xl px-4 pt-6 md:px-6 lg:px-8">
        <Link href="/tools" className="text-primary inline-flex min-h-11 items-center underline">
          {t("back")}
        </Link>
      </div>
      <PageHeader
        title={server.name}
        body={server.slug}
        actions={<DeleteMcpServerDialog orgId={orgId} server={server} />}
      />
      <div className="mx-auto w-full max-w-5xl px-4 pb-16 md:px-6 lg:px-8">
        <McpConnection orgId={orgId} server={server} />
        <McpToolList orgId={orgId} tools={server.tools} />
      </div>
    </div>
  );
}
