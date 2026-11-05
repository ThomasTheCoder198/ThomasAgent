"use client";

import { Check, ChevronDown } from "lucide-react";
import { useLocale, useTranslations } from "next-intl";
import { useId, useMemo, useState } from "react";

import { ListStates } from "@/components/ListStates";
import {
  Command,
  CommandEmpty,
  CommandGroup,
  CommandInput,
  CommandItem,
  CommandList,
} from "@/components/ui/Command";
import { Popover, PopoverContent, PopoverTrigger } from "@/components/ui/Popover";
import { Skeleton } from "@/components/ui/Skeleton";
import { fieldFocus } from "@/components/ui/focus";
import { ModelRowText } from "@/features/registry/components/ModelRowText";
import type { Model } from "@/features/registry/types";
import { listModelsPage } from "@/features/settings/api";
import { useCursorList } from "@/hooks/useCursorList";
import type { Locale } from "@/i18n/config";
import { cn } from "@/lib/cn";
import { PAGE_SIZE } from "@/lib/pagination";

const CHAT_CAPABILITY = "chat";
const getId = (m: Model) => m.id;

type Props = {
  /** False when the org has no chat model at all: nothing to pick. */
  hasModels: boolean;
  /** Models the page already holds (the default one): names the current value without a fetch. */
  models: Model[];
  providerNames: Readonly<Record<string, string>>;
  modelId: string | undefined;
  onModelChange: (id: string) => void;
  /** The composer's pill styling for the trigger. */
  className?: string;
};

type OptionsProps = Pick<Props, "providerNames" | "modelId"> & { onPick: (model: Model) => void };

/** The open popover's list: chat models 20 at a time as it scrolls, search sent to the server as `q`. */
function ModelOptions({ providerNames, modelId, onPick }: OptionsProps) {
  const t = useTranslations("chat");
  const locale = useLocale() as Locale;
  const [q, setQ] = useState("");
  const fetchPage = useMemo(() => listModelsPage(locale, undefined, CHAT_CAPABILITY), [locale]);
  const list = useCursorList(fetchPage, { limit: PAGE_SIZE.models, q, getId });
  return (
    // The server filters; cmdk must not filter again over a partial page.
    <Command shouldFilter={false}>
      <CommandInput
        value={q}
        onValueChange={setQ}
        placeholder={t("searchModel")}
        aria-label={t("searchModel")}
      />
      <CommandList>
        {list.status === "end" && list.items.length === 0 && <CommandEmpty>{t("noModel")}</CommandEmpty>}
        <CommandGroup>
          {list.items.map((m) => (
            <CommandItem key={m.id} value={m.id} title={m.displayName} onSelect={() => onPick(m)}>
              <ModelRowText model={m} providerNames={providerNames} />
              <Check
                aria-hidden
                className={cn("text-primary size-4 shrink-0", m.id !== modelId && "invisible")}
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

/** Composer model chip: a searchable, paged popover (Popover + Command) like Settings' model combobox. */
export function ModelPicker({ hasModels, models, providerNames, modelId, onModelChange, className }: Props) {
  const t = useTranslations("chat");
  const [open, setOpen] = useState(false);
  const [picked, setPicked] = useState<Model | null>(null);
  const panelId = useId();
  if (!hasModels) return null;
  const selected = models.find((m) => m.id === modelId) ?? (picked?.id === modelId ? picked : undefined);
  return (
    <Popover open={open} onOpenChange={setOpen}>
      <PopoverTrigger asChild>
        <button
          type="button"
          role="combobox"
          aria-label={t("model")}
          aria-expanded={open}
          aria-controls={panelId}
          title={selected?.displayName}
          className={cn(
            fieldFocus,
            "flex items-center justify-between gap-2 rounded-full border bg-transparent text-start text-sm transition-[color,border-color,box-shadow] duration-150",
            className,
          )}
        >
          <span className={cn("truncate", !selected && "text-muted-foreground")}>
            {selected ? selected.displayName : t("chooseModel")}
          </span>
          <ChevronDown aria-hidden className="size-4 shrink-0 opacity-50" />
        </button>
      </PopoverTrigger>
      <PopoverContent
        id={panelId}
        align="start"
        className="w-(--layer-popover-width) min-w-(--radix-popover-trigger-width) p-0"
      >
        <ModelOptions
          providerNames={providerNames}
          modelId={modelId}
          onPick={(model) => {
            setPicked(model);
            onModelChange(model.id);
            setOpen(false);
          }}
        />
      </PopoverContent>
    </Popover>
  );
}
