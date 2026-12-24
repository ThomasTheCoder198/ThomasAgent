"use client";

import { Bot, Check, ChevronDown, LibraryBig } from "lucide-react";
import Link from "next/link";
import { useTranslations } from "next-intl";

import { Badge } from "@/components/ui/Badge";
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuSeparator,
  DropdownMenuTrigger,
} from "@/components/ui/DropdownMenu";
import { pressFocus } from "@/components/ui/focus";
import { cn } from "@/lib/cn";
import type { Agent } from "@/lib/core/types";
import { AGENTS_ROUTE } from "@/features/agents/contract";

/** With fewer Agents than this there is nothing to choose. */
const MIN_AGENTS_TO_CHOOSE = 2;

type Props = { agents: Agent[]; agentId: string | undefined; onChange: (id: string) => void };

/** Whether a new chat offers a choice of Agent; false leaves the header chip a plain label. */
export function canPickAgent(agents: Agent[]) {
  return agents.length >= MIN_AGENTS_TO_CHOOSE;
}

function AgentRow({ agent, current }: { agent: Agent; current: boolean }) {
  const t = useTranslations("chat");
  return (
    <>
      <span className="min-w-0 flex-1">
        <span className="block truncate font-medium">{agent.name}</span>
        <span className="text-muted-foreground mt-0.5 flex min-w-0 items-center gap-1.5 text-xs">
          <LibraryBig aria-hidden className="size-3.5 shrink-0" />
          {agent.kbMissing ? (
            <Badge variant="warning" className="h-5 px-2">
              {t("kbDeletedShort")}
            </Badge>
          ) : (
            <span className="truncate" title={agent.kbName || t("kbNameUnavailableTitle")}>
              {agent.kbName || t("kbNameUnavailable")}
            </span>
          )}
        </span>
      </span>
      <Check aria-hidden className={cn("text-primary size-4", !current && "invisible")} />
    </>
  );
}

/**
 * Radix menus have no open-focus hook, and they focus the first row once the content has mounted. Focusing the
 * current Agent a tick later starts the keyboard where the choice is.
 */
function focusOnOpen(row: HTMLElement | null) {
  if (row) setTimeout(() => row.focus(), 0);
}

/**
 * The header's Agent chip as the picker (R12): a menu of the org's Agents anchored to the chip, each with its
 * Knowledge Base. Radix gives the menu semantics, Esc, and focus back on the chip. Only mounted for an empty new
 * chat; a conversation stays bound to its Agent, so the header shows a plain chip there.
 */
export function AgentPicker({ agents, agentId, onChange }: Props) {
  const t = useTranslations("chat");
  if (!canPickAgent(agents)) return null;
  const current = agents.find((a) => a.id === agentId);
  return (
    <DropdownMenu>
      <DropdownMenuTrigger
        aria-label={current ? `${t("agent")}: ${current.name}` : t("agent")}
        className={cn(
          pressFocus,
          "border-border text-foreground hover:bg-accent data-[state=open]:bg-accent inline-flex h-8 max-w-56 min-w-0 shrink items-center gap-1.5 rounded-full border px-2.5 text-xs font-medium transition-colors max-md:h-11 max-md:px-3.5",
        )}
      >
        <Bot aria-hidden className="size-3.5 shrink-0" />
        <span className="truncate">{current?.name}</span>
        <ChevronDown aria-hidden className="text-muted-foreground size-3.5 shrink-0" />
      </DropdownMenuTrigger>
      <DropdownMenuContent align="start" className="w-80 max-w-(--layer-max-width)" aria-label={t("agent")}>
        {agents.map((agent) => (
          <DropdownMenuItem
            key={agent.id}
            role="menuitemradio"
            aria-checked={agent.id === agentId}
            ref={agent.id === agentId ? focusOnOpen : undefined}
            onSelect={() => onChange(agent.id)}
            className="items-start py-2"
          >
            <AgentRow agent={agent} current={agent.id === agentId} />
          </DropdownMenuItem>
        ))}
        <DropdownMenuSeparator />
        <DropdownMenuItem asChild>
          <Link href={AGENTS_ROUTE}>{t("manageAgents")}</Link>
        </DropdownMenuItem>
      </DropdownMenuContent>
    </DropdownMenu>
  );
}
