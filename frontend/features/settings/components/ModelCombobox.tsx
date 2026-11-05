"use client";

import { Check, ChevronDown, RefreshCw } from "lucide-react";
import { useLocale, useTranslations } from "next-intl";
import { useId, useMemo, useState } from "react";

import {
  Command,
  CommandEmpty,
  CommandGroup,
  CommandInput,
  CommandItem,
  CommandList,
} from "@/components/ui/Command";
import { ListStates } from "@/components/ListStates";
import { Skeleton } from "@/components/ui/Skeleton";
import { fieldFocus } from "@/components/ui/focus";
import { Popover, PopoverContent, PopoverTrigger } from "@/components/ui/Popover";
import type { FieldControlProps } from "@/components/ui/Field";
import { ModelRowText } from "@/features/registry/components/ModelRowText";
import type { Model } from "@/features/registry/types";
import { useCursorList } from "@/hooks/useCursorList";
import type { Locale } from "@/i18n/config";
import { cn } from "@/lib/cn";
import { PAGE_SIZE } from "@/lib/pagination";

import { listModelsPage } from "../api";
import { modelFacts } from "../model-facts";
import { fitsRole, missingCapabilities, type SettingsRole } from "../role-fit";

type Props = {
  control: FieldControlProps;
  role: SettingsRole;
  /** The chosen provider; the list pages from the server (`GET /models?providerId=&q=`). */
  providerId: string | undefined;
  /** Provider id -> name, shown under each model so same-named models of different providers differ. */
  providerNames: Readonly<Record<string, string>>;
  /** Models the page already holds: used to name the current value without a fetch. */
  models: Model[];
  value: string | undefined;
  onChange: (id: string) => void;
  disabled?: boolean;
  placeholder: string;
  /** "Not capable for {role}" group heading. */
  roleLabel: string;
  /** Re-syncs the provider's list; omitted when the page cannot (no provider, or no handler). */
  onSync?: () => Promise<void>;
};

function SyncButton({ onSync }: { onSync: () => Promise<void> }) {
  const t = useTranslations("settings");
  const [pending, setPending] = useState(false);
  async function run() {
    setPending(true);
    try {
      await onSync();
    } finally {
      setPending(false);
    }
  }
  return (
    <button
      type="button"
      onClick={() => void run()}
      disabled={pending}
      className="hover:text-foreground inline-flex min-h-8 items-center gap-1.5 underline-offset-4 hover:underline disabled:opacity-60 max-md:min-h-11"
    >
      <RefreshCw aria-hidden className={cn("size-3.5", pending && "animate-spin")} />
      {t("syncList")}
    </button>
  );
}

const getId = (m: Model) => m.id;

type OptionsProps = Pick<
  Props,
  "role" | "roleLabel" | "providerId" | "providerNames" | "value" | "onSync"
> & {
  onPick: (model: Model) => void;
};

/** The open popover's list: 20 models per page loaded as it scrolls, search sent to the server as `q`. */
function ModelOptions({ role, roleLabel, providerId, providerNames, value, onPick, onSync }: OptionsProps) {
  const t = useTranslations("settings");
  const locale = useLocale() as Locale;
  const listId = useId();
  const [q, setQ] = useState("");
  const fetchPage = useMemo(() => listModelsPage(locale, providerId), [locale, providerId]);
  const list = useCursorList(fetchPage, { limit: PAGE_SIZE.models, q, getId });
  const fit = list.items.filter((m) => fitsRole(m, role));
  const unfit = list.items.filter((m) => !fitsRole(m, role));
  const sync = onSync
    ? async () => {
        await onSync();
        list.reset();
      }
    : undefined;
  return (
    <>
      {/* The server filters; cmdk must not filter again over a partial page. */}
      <Command shouldFilter={false}>
        <CommandInput
          value={q}
          onValueChange={setQ}
          placeholder={t("searchModel")}
          aria-label={t("searchModel")}
        />
        <CommandList id={listId}>
          {list.status === "end" && list.items.length === 0 && <CommandEmpty>{t("noModel")}</CommandEmpty>}
          <CommandGroup>
            {fit.map((m) => (
              <CommandItem key={m.id} value={m.id} title={m.displayName} onSelect={() => onPick(m)}>
                <ModelRowText model={m} providerNames={providerNames} />
                <span className="tabular text-muted-foreground shrink-0 text-xs">{modelFacts(m)}</span>
                <Check
                  aria-hidden
                  className={cn("text-primary size-4 shrink-0", m.id !== value && "invisible")}
                />
              </CommandItem>
            ))}
          </CommandGroup>
          {unfit.length > 0 && (
            <CommandGroup heading={t("unfitGroup", { role: roleLabel })}>
              {unfit.map((m) => (
                <CommandItem key={m.id} value={m.id} title={m.displayName} disabled>
                  <span className="min-w-0 flex-1 truncate">
                    {m.displayName}
                    <span className="ml-2 text-xs">
                      ·{" "}
                      {m.capabilities.length === 0
                        ? t("unknownCapabilities")
                        : t("missingCaps", { caps: missingCapabilities(m, role).join(", ") })}
                    </span>
                  </span>
                </CommandItem>
              ))}
            </CommandGroup>
          )}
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
      <div className="border-divider text-muted-foreground text-caption flex items-center justify-between gap-3 border-t px-3 py-2">
        <span className="tabular">{list.hasMore ? "" : t("modelCount", { count: list.items.length })}</span>
        {sync && <SyncButton onSync={sync} />}
      </div>
    </>
  );
}

/**
 * Searchable model list for one provider (O6, shadcn Combobox: Popover + Command): models fit for the role first;
 * the rest grouped below, dimmed and not selectable, so the operator sees why a model is missing. OpenRouter alone
 * lists about 500, so the list loads 20 at a time and the search runs on the server (FB-5b).
 */
export function ModelCombobox({
  control,
  role,
  providerId,
  providerNames,
  models,
  value,
  onChange,
  disabled,
  placeholder,
  roleLabel,
  onSync,
}: Props) {
  const [open, setOpen] = useState(false);
  const [picked, setPicked] = useState<Model | null>(null);
  const selected = models.find((m) => m.id === value) ?? (picked?.id === value ? picked : undefined);
  const panelId = useId();
  return (
    <Popover open={open} onOpenChange={setOpen}>
      <PopoverTrigger asChild>
        <button
          {...control}
          type="button"
          role="combobox"
          aria-expanded={open}
          aria-controls={panelId}
          disabled={disabled}
          title={selected?.displayName}
          className={cn(
            fieldFocus,
            "border-input bg-field text-foreground aria-invalid:border-destructive flex h-10 w-full min-w-0 items-center justify-between gap-2 rounded-sm border px-3 text-start text-sm transition-[color,border-color,box-shadow] duration-150 disabled:cursor-not-allowed disabled:opacity-60 max-md:min-h-11",
          )}
        >
          <span className={cn("truncate", !selected && "text-muted-foreground")}>
            {selected ? selected.displayName : placeholder}
          </span>
          <ChevronDown aria-hidden className="text-muted-foreground size-4 shrink-0" />
        </button>
      </PopoverTrigger>
      <PopoverContent
        id={panelId}
        className="w-(--layer-popover-width) min-w-(--radix-popover-trigger-width) p-0"
      >
        <ModelOptions
          role={role}
          roleLabel={roleLabel}
          providerId={providerId}
          providerNames={providerNames}
          value={value}
          onSync={onSync}
          onPick={(model) => {
            setPicked(model);
            onChange(model.id);
            setOpen(false);
          }}
        />
      </PopoverContent>
    </Popover>
  );
}
