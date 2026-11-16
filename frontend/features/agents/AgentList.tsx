"use client";

import { ChevronRight } from "lucide-react";
import Link from "next/link";
import { useLocale, useTranslations } from "next-intl";
import { useMemo, useState } from "react";

import { ListStates } from "@/components/ListStates";
import { SearchField } from "@/components/ui/SearchField";
import { Skeleton } from "@/components/ui/Skeleton";
import { KB_TOOL_NAMES } from "@/features/chat/contract";
import { EmptyState } from "@/features/shell/EmptyState";
import { useCursorList } from "@/hooks/useCursorList";
import type { Locale } from "@/i18n/config";
import type { Agent } from "@/lib/core/types";
import { PAGE_SIZE } from "@/lib/pagination";
import { staggerStyle } from "@/lib/stagger";

import { listAgentsPage } from "./api";
import { AgentMeta } from "./components/AgentMeta";
import { agentPage, toAgentRow, type ChatModelNames } from "./contract";

type Props = {
  orgId: string;
  /** The first page the server rendered, and the cursor of the page after it. */
  agents: Agent[];
  next: string | null;
  models: ChatModelNames;
};

const getId = (agent: Agent) => agent.id;

/**
 * Ruled rows, one per Agent, the whole row a link. Wide screens put the name beside what the Agent is built
 * from; on phones the facts stack under the name so nothing is squeezed. Loads 20 at a time as the page scrolls;
 * the search box (server `q`) appears once there is more than one page.
 */
export function AgentList({ orgId, agents, next, models }: Props) {
  const t = useTranslations("agents");
  const common = useTranslations("common");
  const locale = useLocale() as Locale;
  const [q, setQ] = useState("");
  const fetchPage = useMemo(() => listAgentsPage(orgId, locale), [orgId, locale]);
  const list = useCursorList(fetchPage, {
    limit: PAGE_SIZE.agents,
    q,
    getId,
    initial: { items: agents, page: { cursor: next, limit: PAGE_SIZE.agents } },
  });
  const searchable = next !== null || q !== "";
  const rows = list.items.map((agent) => toAgentRow(agent, models));
  const empty = <EmptyState level="h2" line="model" title={t("empty")} body={t("emptyCreate")} />;
  return (
    <>
      {searchable && (
        <div className="pb-3">
          <SearchField
            framed
            value={q}
            onValueChange={setQ}
            clearLabel={common("clearSearch")}
            aria-label={t("searchLabel")}
            placeholder={t("searchPlaceholder")}
          />
        </div>
      )}
      {rows.length > 0 && (
        <ul aria-label={t("title")} className="-mx-3">
          {rows.map(({ agent, chatModel }, index) => (
            <li key={agent.id} style={staggerStyle(index)} className="animate-rise">
              <Link
                href={agentPage(agent.id)}
                className="group border-divider hover:bg-accent/50 flex min-h-11 items-center gap-4 border-b px-3 py-3 transition-colors md:py-4"
              >
                <span className="flex min-w-0 flex-1 flex-col gap-2 md:flex-row md:items-center md:gap-6">
                  <span className="min-w-0 md:flex-1">
                    <span className="block truncate text-base font-semibold" title={agent.name}>
                      {agent.name}
                    </span>
                    {agent.description && (
                      <span
                        className="text-muted-foreground block truncate text-sm"
                        title={agent.description}
                      >
                        {agent.description}
                      </span>
                    )}
                  </span>
                  <span className="min-w-0 md:max-w-[55%] md:shrink-0">
                    <AgentMeta
                      kbName={agent.kbName}
                      lines={["kb"]}
                      toolCount={KB_TOOL_NAMES.length}
                      model={chatModel}
                      kbMissing={agent.kbMissing === true}
                    />
                  </span>
                </span>
                <ChevronRight
                  aria-hidden
                  className="text-muted-foreground group-hover:text-foreground size-4 shrink-0 transition-transform group-hover:translate-x-0.5"
                />
              </Link>
            </li>
          ))}
        </ul>
      )}
      <ListStates
        status={list.status}
        count={list.items.length}
        requestId={list.requestId}
        onRetry={list.retry}
        sentinelRef={list.sentinelRef}
        skeleton={<Skeleton className="h-14 w-full" />}
        empty={q ? <p className="text-muted-foreground py-6 text-sm">{t("noMatch")}</p> : empty}
      />
    </>
  );
}
