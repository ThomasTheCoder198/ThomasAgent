"use client";

import { Check, ChevronsUpDown } from "lucide-react";
import { useLocale, useTranslations } from "next-intl";
import { useId, useMemo, useState } from "react";

import { ListStates } from "@/components/ListStates";
import { Button } from "@/components/ui/Button";
import { Popover, PopoverContent, PopoverTrigger } from "@/components/ui/Popover";
import { SearchField } from "@/components/ui/SearchField";
import { Skeleton } from "@/components/ui/Skeleton";
import { useCursorList } from "@/hooks/useCursorList";
import type { Locale } from "@/i18n/config";
import { cn } from "@/lib/cn";
import { PAGE_SIZE } from "@/lib/pagination";
import { listOrganizationsPage } from "@/features/orgs/api";
import type { Organization } from "@/features/orgs/contract";

type Props = {
  /** The org the numbers are filtered to, or null for every org. */
  selected: { id: string; name: string } | null;
  onChange: (orgId: string | null) => void;
};

const getId = (org: Organization) => org.id;
const ROW =
  "hover:bg-accent focus-visible:bg-accent flex min-h-11 w-full min-w-0 items-center gap-2 rounded-sm px-2 text-left text-sm outline-hidden md:min-h-9";

/**
 * Org filter as a searchable dropdown: orgs can number in the dozens, so the list is paged from core like the
 * sidebar switcher and a long name truncates (full name in the title) instead of widening the control.
 */
export function OrgFilter({ selected, onChange }: Props) {
  const t = useTranslations("usage");
  const orgsT = useTranslations("orgs");
  const locale = useLocale() as Locale;
  const labelId = useId();
  const [open, setOpen] = useState(false);
  const [q, setQ] = useState("");
  const fetchPage = useMemo(() => listOrganizationsPage(locale), [locale]);
  const list = useCursorList(fetchPage, {
    limit: PAGE_SIZE.orgSwitcher,
    q,
    getId,
    enabled: open,
    loadMarginPx: 0,
  });
  const busy = list.status === "refreshing" || list.status === "loadingMore";
  const pick = (id: string | null) => {
    setOpen(false);
    setQ("");
    onChange(id);
  };
  const current = selected?.name ?? t("orgAll");
  return (
    <div className="flex min-w-0 flex-col gap-1.5">
      <span id={labelId} className="text-muted-foreground text-xs font-medium">
        {t("scopeLabel")}
      </span>
      <Popover open={open} onOpenChange={setOpen}>
        <PopoverTrigger asChild>
          <Button
            variant="outline"
            aria-label={`${t("scopeLabel")}: ${current}`}
            title={current}
            className="w-full min-w-0 justify-between max-md:min-h-11 sm:w-64"
          >
            <span className="min-w-0 truncate">{current}</span>
            <ChevronsUpDown aria-hidden className="text-muted-foreground shrink-0" />
          </Button>
        </PopoverTrigger>
        <PopoverContent className="flex w-(--radix-popover-trigger-width) max-w-(--layer-max-width) min-w-64 flex-col gap-1 p-1">
          <SearchField
            value={q}
            onValueChange={setQ}
            clearLabel={t("orgSearchClear")}
            busy={busy}
            aria-label={orgsT("searchLabel")}
            placeholder={orgsT("searchPlaceholder")}
          />
          <div
            role="listbox"
            aria-labelledby={labelId}
            aria-busy={busy}
            className="scroll-quiet max-h-60 overflow-y-auto"
          >
            {q === "" && (
              <button
                type="button"
                role="option"
                aria-selected={selected === null}
                className={ROW}
                onClick={() => pick(null)}
              >
                <span className="min-w-0 flex-1 truncate">{t("orgAll")}</span>
                {selected === null && <Check aria-hidden className="size-4 shrink-0" />}
              </button>
            )}
            {list.items.map((org) => (
              <button
                key={org.id}
                type="button"
                role="option"
                aria-selected={org.id === selected?.id}
                title={org.name}
                className={cn(ROW)}
                onClick={() => pick(org.id)}
              >
                <span className="min-w-0 flex-1 truncate">{org.name}</span>
                {org.id === selected?.id && <Check aria-hidden className="size-4 shrink-0" />}
              </button>
            ))}
            <ListStates
              showMoreSkeleton={false}
              status={list.status}
              count={list.items.length}
              requestId={list.requestId}
              onRetry={list.retry}
              sentinelRef={list.sentinelRef}
              skeleton={<Skeleton className="h-8 w-full" />}
              empty={<p className="text-muted-foreground px-2 py-2 text-sm">{orgsT("noMatch")}</p>}
            />
          </div>
        </PopoverContent>
      </Popover>
    </div>
  );
}
