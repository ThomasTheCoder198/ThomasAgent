"use client";

import { Bot, ScanSearch } from "lucide-react";
import { usePathname } from "next/navigation";
import { useTranslations } from "next-intl";

import { Badge } from "@/components/ui/Badge";
import { Button } from "@/components/ui/Button";
import type { Agent } from "@/lib/core/types";
import { MenuButton } from "@/features/shell/MenuButton";
import { pageOwnsHeader } from "@/features/shell/shell-menu";

import { AgentPicker, canPickAgent } from "./AgentPicker";

type AgentChoice = { agents: Agent[]; agentId: string | undefined; onChange: (id: string) => void };

type Props = {
  title: string;
  agentName?: string;
  /** Set only while a new chat can still change Agent; the chip is then the picker (R12). */
  choice?: AgentChoice;
  runId?: string;
  onInspect?: () => void;
};

/**
 * The conversation's bar: title, Agent, run id and the inspector. Below md it carries the shell's menu
 * button only when the shell leaves the mobile bar to this page, so phones never get two bars.
 */
export function ChatHeader({ title, agentName, choice, runId, onInspect }: Props) {
  const t = useTranslations("chat");
  const shell = useTranslations("shell");
  const ownsMobileBar = pageOwnsHeader(usePathname() ?? "");
  return (
    <header className="border-divider bg-background flex h-14 shrink-0 items-center gap-3 border-b px-4 md:px-6">
      {ownsMobileBar && <MenuButton />}
      <h1 className="min-w-0 truncate text-base leading-snug font-semibold md:text-lg">
        {title.trim() || shell("untitled")}
      </h1>
      {choice && canPickAgent(choice.agents) ? (
        <AgentPicker agents={choice.agents} agentId={choice.agentId} onChange={choice.onChange} />
      ) : (
        agentName && (
          <Badge variant="outline" className="hidden sm:inline-flex">
            <Bot aria-hidden />
            {agentName}
          </Badge>
        )
      )}
      {runId && (
        <span className="tabular text-muted-foreground hidden shrink-0 text-xs sm:inline">{runId}</span>
      )}
      {onInspect && (
        <Button
          variant="ghost"
          size="icon"
          aria-label={t("inspect")}
          title={t("inspect")}
          onClick={onInspect}
          className="ml-auto"
        >
          <ScanSearch aria-hidden />
        </Button>
      )}
    </header>
  );
}
