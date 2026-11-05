"use client";

import { Check, ChevronDown } from "lucide-react";
import { useLocale, useTranslations } from "next-intl";
import { useId, useMemo, useState } from "react";

import { ListStates } from "@/components/ListStates";
import { Command, CommandGroup, CommandInput, CommandItem, CommandList } from "@/components/ui/Command";
import type { FieldControlProps } from "@/components/ui/Field";
import { fieldFocus } from "@/components/ui/focus";
import { Popover, PopoverContent, PopoverTrigger } from "@/components/ui/Popover";
import { Skeleton } from "@/components/ui/Skeleton";
import { listKnowledgeBasesPage } from "@/features/knowledge-bases/api";
import { useCursorList } from "@/hooks/useCursorList";
import type { Locale } from "@/i18n/config";
import { cn } from "@/lib/cn";
import { PAGE_SIZE } from "@/lib/pagination";
import type { KnowledgeBase } from "@/lib/ragx/types";

type Props = {
  control: FieldControlProps;
  orgId: string;
  /** The chosen KB (its name labels the trigger before the list has loaded). */
  value: KnowledgeBase | undefined;
  onChange: (kb: KnowledgeBase) => void;
};

const getId = (kb: KnowledgeBase) => kb.id;

/** The open list: 20 KBs per page as it scrolls; ragx has no `q`, so the search box filters the loaded rows by name. */
function KbOptions({
  orgId,
  value,
  onPick,
}: {
  orgId: string;
  value: string | undefined;
  onPick: (kb: KnowledgeBase) => void;
}) {
  const t = useTranslations("agents");
  const locale = useLocale() as Locale;
  const fetchPage = useMemo(() => listKnowledgeBasesPage(orgId, locale), [orgId, locale]);
  const list = useCursorList(fetchPage, { limit: PAGE_SIZE.knowledgeBases, getId });
  return (
    <Command>
      <CommandInput placeholder={t("searchKb")} aria-label={t("searchKb")} />
      <CommandList>
        <CommandGroup>
          {list.items.map((kb) => (
            <CommandItem
              key={kb.id}
              value={`${kb.name} ${kb.id}`}
              title={kb.name}
              onSelect={() => onPick(kb)}
            >
              <span className="min-w-0 flex-1 truncate">{kb.name}</span>
              <Check
                aria-hidden
                className={cn("text-primary size-4 shrink-0", kb.id !== value && "invisible")}
              />
            </CommandItem>
          ))}
        </CommandGroup>
        <ListStates
          status={list.status}
          count={list.items.length}
          requestId={list.requestId}
          onRetry={list.retry}
          sentinelRef={list.sentinelRef}
          skeleton={<Skeleton className="mx-2 h-9" />}
        />
      </CommandList>
    </Command>
  );
}

/** Popover + Command combobox for the Agent's one Knowledge Base (replaces a Select that held only one page). */
export function KbPicker({ control, orgId, value, onChange }: Props) {
  const [open, setOpen] = useState(false);
  const panelId = useId();
  return (
    // Modal: the picker sits inside the New Agent dialog, whose scroll lock would otherwise swallow wheel events on
    // this portaled list.
    <Popover open={open} onOpenChange={setOpen} modal>
      <PopoverTrigger asChild>
        <button
          {...control}
          type="button"
          role="combobox"
          aria-expanded={open}
          aria-controls={panelId}
          title={value?.name}
          className={cn(
            fieldFocus,
            "border-input bg-field text-foreground flex h-10 w-full min-w-0 items-center justify-between gap-2 rounded-sm border px-3 text-start text-sm transition-[color,border-color,box-shadow] duration-150 max-md:min-h-11",
          )}
        >
          <span className="truncate">{value?.name}</span>
          <ChevronDown aria-hidden className="text-muted-foreground size-4 shrink-0" />
        </button>
      </PopoverTrigger>
      <PopoverContent id={panelId} className="w-(--radix-popover-trigger-width) p-0">
        <KbOptions
          orgId={orgId}
          value={value?.id}
          onPick={(kb) => {
            onChange(kb);
            setOpen(false);
          }}
        />
      </PopoverContent>
    </Popover>
  );
}
