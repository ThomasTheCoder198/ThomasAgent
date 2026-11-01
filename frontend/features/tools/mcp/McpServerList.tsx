"use client";
import Link from "next/link";
import { useLocale, useTranslations } from "next-intl";
import { lineText } from "@/components/lines";
import { mcpPage } from "../contract";
import { McpStatus } from "./McpStatus";
import { formatCheckedAt } from "./format";
import type { MCPServer } from "./types";
export function McpServerList({ servers }: { servers: MCPServer[] }) {
  const t = useTranslations("mcp"),
    locale = useLocale();
  if (!servers.length) return <p className="text-muted-foreground py-6">{t("empty")}</p>;
  return (
    <ul className="divide-border divide-y border-y">
      {servers.map((server) => (
        <li key={server.id}>
          <Link
            href={mcpPage(server.id)}
            className="hover:bg-accent focus-visible:ring-ring grid min-w-0 gap-4 py-5 focus-visible:ring-2 md:grid-cols-[2fr_1fr_1fr]"
          >
            <div className="min-w-0">
              <span className={`font-semibold break-words ${lineText.mcp}`}>{server.name}</span>
              <p className="text-muted-foreground font-mono text-sm break-all">{server.slug}</p>
              <p className="text-muted-foreground text-sm">
                {t(`transport.${server.transport}`)} · {t(`auth.${server.authKind}`)}
              </p>
            </div>
            <div>
              <McpStatus status={server.status} />
              <p className="text-sm">{t("toolCount", { count: server.toolCount })}</p>
            </div>
            <div className="text-sm">
              <p className="text-muted-foreground">{t("lastChecked")}</p>
              <p className="font-mono break-words">
                {server.lastCheckedAt ? formatCheckedAt(server.lastCheckedAt, locale) : t("neverChecked")}
              </p>
            </div>
          </Link>
        </li>
      ))}
    </ul>
  );
}
