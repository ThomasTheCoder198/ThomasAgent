"use client";
import { useState } from "react";
import { useLocale, useTranslations } from "next-intl";
import { useRouter } from "next/navigation";
import { Button } from "@/components/ui/Button";
import { useNotify } from "@/lib/useNotify";
import { ApiError } from "@/lib/api/client";
import { ErrorCode } from "@/lib/errors/codes.gen";
import type { Locale } from "@/i18n/config";
import { testMcpServer, refreshMcpServer, startMcpOAuth } from "./api";
import { McpSecretDialog } from "./McpSecretDialog";
import { McpStatus } from "./McpStatus";
import { formatCheckedAt } from "./format";
import type { MCPServer } from "./types";
const CONNECTION_ERROR_STATUS = 400;
function useMcpActions(orgId: string, server: MCPServer) {
  const t = useTranslations("mcp"),
    locale = useLocale() as Locale,
    router = useRouter(),
    notify = useNotify();
  const [pending, setPending] = useState<string | null>(null);
  async function test() {
    const result = await testMcpServer(orgId, server.id, locale);
    if (result.ok) notify.success(t("testOk", { count: result.toolCount }));
    else
      notify.error(
        new ApiError(
          result.errorCode && result.errorCode in ErrorCode
            ? (result.errorCode as ErrorCode)
            : ErrorCode.MCP_UNAVAILABLE,
          t("testFailed"),
          CONNECTION_ERROR_STATUS,
        ),
      );
  }
  async function oauth() {
    const result = await startMcpOAuth(orgId, server.id, locale);
    const url = new URL(result.authorizationUrl);
    if (!["https:", "http:"].includes(url.protocol))
      throw new ApiError(ErrorCode.MCP_OAUTH_FAILED, t("oauthError"), CONNECTION_ERROR_STATUS);
    window.location.assign(url.toString());
  }
  async function run(action: "test" | "refresh" | "oauth") {
    if (pending) return;
    setPending(action);
    try {
      if (action === "oauth") await oauth();
      else if (action === "test") await test();
      else {
        await refreshMcpServer(orgId, server.id, locale);
        notify.success(t("refreshed"));
      }
    } catch (error) {
      notify.error(error);
    } finally {
      setPending(null);
      router.refresh();
    }
  }
  return { pending, run };
}
function McpFacts({ server }: { server: MCPServer }) {
  const t = useTranslations("mcp"),
    locale = useLocale();
  const facts = [
    [t("url"), server.url],
    [t("transportLabel"), t("transport." + server.transport)],
    [t("authLabel"), t("auth." + server.authKind)],
    [
      t("lastChecked"),
      server.lastCheckedAt ? formatCheckedAt(server.lastCheckedAt, locale) : t("neverChecked"),
    ],
  ];
  if (server.headerName) facts.push([t("headerName"), server.headerName]);
  if (server.authKind !== "none")
    facts.push([t("secret"), t(server.hasSecret ? "secretSet" : "secretUnset")]);
  return (
    <dl className="mt-4 grid min-w-0 gap-4 text-sm sm:grid-cols-2">
      {facts.map(([label, value]) => (
        <div key={label} className="min-w-0">
          <dt className="text-muted-foreground">{label}</dt>
          <dd className="font-mono break-all">{value}</dd>
        </div>
      ))}
    </dl>
  );
}
export function McpConnection({ orgId, server }: { orgId: string; server: MCPServer }) {
  const t = useTranslations("mcp"),
    { pending, run } = useMcpActions(orgId, server);
  return (
    <section className="border-border border-t py-6">
      <h2 className="mb-4 text-lg font-semibold">{t("connection")}</h2>
      <McpStatus status={server.status} />
      <McpFacts server={server} />
      {server.lastErrorCode && <p className="mt-4 font-mono text-sm break-all">{server.lastErrorCode}</p>}
      <p className="text-muted-foreground mt-6 text-sm">{t("testHint")}</p>
      <div className="mt-4 flex flex-wrap gap-3">
        {server.authKind === "header" && <McpSecretDialog orgId={orgId} server={server} />}
        {server.authKind === "oauth" && (
          <Button
            variant="outline"
            disabled={pending !== null}
            pending={pending === "oauth"}
            onClick={() => void run("oauth")}
          >
            {t(
              server.status === "auth_required" || server.status === "ok" || server.hasSecret
                ? "reconnect"
                : "connect",
            )}
          </Button>
        )}
        {(["test", "refresh"] as const).map((action) => (
          <Button
            key={action}
            variant="outline"
            disabled={pending !== null}
            pending={pending === action}
            onClick={() => void run(action)}
          >
            {t(action)}
          </Button>
        ))}
      </div>
    </section>
  );
}
