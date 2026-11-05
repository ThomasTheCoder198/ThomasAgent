"use client";

import { Check } from "lucide-react";
import Link from "next/link";
import { useLocale, useTranslations } from "next-intl";
import { useEffect, useMemo, useRef, type KeyboardEvent, type RefObject } from "react";

import { ListStates } from "@/components/ListStates";
import { DropdownMenuItem } from "@/components/ui/DropdownMenu";
import { SearchField } from "@/components/ui/SearchField";
import { Skeleton } from "@/components/ui/Skeleton";
import { useCursorList } from "@/hooks/useCursorList";
import type { Locale } from "@/i18n/config";
import { PAGE_SIZE, type PageMeta } from "@/lib/pagination";

import { listOrganizationsPage } from "./api";
import { orgHome, type Organization } from "./contract";
import { rememberOrgs } from "./known-orgs";
import { OrgStatusDot } from "./OrgStatusDot";

type Props = {
  q: string;
  onQueryChange: (query: string) => void;
  /** The first page the server rendered. */
  initial: { items: Organization[]; page: PageMeta };
  currentId: string | undefined;
};

const MENU_LIST_CLASS = "scroll-quiet max-h-40 overflow-y-auto";
const CLEAR_SEARCH_LABEL = { en: "Clear search", vi: "X\u00f3a t\u00ecm ki\u1ebfm" } as const;
const getId = (org: Organization) => org.id;

function navigateSearch(event: KeyboardEvent<HTMLInputElement>, rowsRef: RefObject<HTMLDivElement | null>) {
  if (event.key === "Escape") return;
  event.stopPropagation();
  if (event.key !== "ArrowDown" && event.key !== "ArrowUp") return;
  event.preventDefault();
  const rows = rowsRef.current?.querySelectorAll<HTMLElement>('[role="menuitem"]');
  const target = event.key === "ArrowDown" ? rows?.[0] : rows?.[rows.length - 1];
  target?.focus();
}

/** The switcher's org rows: 5 first, the rest as the menu scrolls; a search box once there is more than one page. */
export function OrgMenuList({ initial, currentId, q, onQueryChange: setQ }: Props) {
  const t = useTranslations("orgs");
  const locale = useLocale() as Locale;
  const rowsRef = useRef<HTMLDivElement>(null);
  const fetchPage = useMemo(() => listOrganizationsPage(locale), [locale]);
  const list = useCursorList(fetchPage, { limit: PAGE_SIZE.orgSwitcher, q, initial, getId, loadMarginPx: 0 });
  const busy = list.status === "refreshing" || list.status === "loadingMore";
  const searchable = initial.page.cursor !== null || q !== "";
  useEffect(() => rememberOrgs(list.items), [list.items]);
  return (
    <>
      {searchable && (
        <SearchField
          value={q}
          onValueChange={setQ}
          clearLabel={CLEAR_SEARCH_LABEL[locale]}
          busy={busy}
          onKeyDown={(event) => navigateSearch(event, rowsRef)}
          aria-label={t("searchLabel")}
          placeholder={t("searchPlaceholder")}
        />
      )}
      <div ref={rowsRef} className={MENU_LIST_CLASS} aria-busy={busy}>
        {list.items.map((org) => (
          <DropdownMenuItem key={org.id} asChild>
            <Link
              href={orgHome(org.id)}
              title={org.name}
              aria-current={org.id === currentId ? "true" : undefined}
            >
              <OrgStatusDot status={org.ragxStatus} label={t(`status.${org.ragxStatus}`)} />
              <span className="min-w-0 flex-1 truncate">{org.name}</span>
              {org.id === currentId && <Check aria-hidden className="size-4 shrink-0" />}
            </Link>
          </DropdownMenuItem>
        ))}
        <ListStates
          showMoreSkeleton={false}
          status={list.status}
          count={list.items.length}
          requestId={list.requestId}
          onRetry={list.retry}
          sentinelRef={list.sentinelRef}
          skeleton={<Skeleton className="h-8 w-full" />}
          empty={<p className="text-muted-foreground px-2 py-2 text-sm">{t("noMatch")}</p>}
        />
      </div>
    </>
  );
}
