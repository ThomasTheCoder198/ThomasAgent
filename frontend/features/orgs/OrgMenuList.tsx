"use client";

import { Check, Search } from "lucide-react";
import Link from "next/link";
import { useLocale, useTranslations } from "next-intl";
import { useEffect, useMemo, useState } from "react";

import { ListStates } from "@/components/ListStates";
import { DropdownMenuItem } from "@/components/ui/DropdownMenu";
import { Input } from "@/components/ui/Input";
import { Skeleton } from "@/components/ui/Skeleton";
import { useCursorList } from "@/hooks/useCursorList";
import type { Locale } from "@/i18n/config";
import { PAGE_SIZE, type PageMeta } from "@/lib/pagination";

import { listOrganizationsPage } from "./api";
import { orgHome, type Organization } from "./contract";
import { rememberOrgs } from "./known-orgs";
import { OrgStatusDot } from "./OrgStatusDot";

type Props = {
  /** The first page the server rendered. */
  initial: { items: Organization[]; page: PageMeta };
  currentId: string | undefined;
};

const MENU_LIST_CLASS = "scroll-quiet max-h-40 overflow-y-auto";
const getId = (org: Organization) => org.id;

/** The switcher's org rows: 5 first, the rest as the menu scrolls; a search box once there is more than one page. */
export function OrgMenuList({ initial, currentId }: Props) {
  const t = useTranslations("orgs");
  const locale = useLocale() as Locale;
  const [q, setQ] = useState("");
  const fetchPage = useMemo(() => listOrganizationsPage(locale), [locale]);
  const list = useCursorList(fetchPage, { limit: PAGE_SIZE.orgSwitcher, q, initial, getId, loadMarginPx: 0 });
  const searchable = initial.page.cursor !== null || q !== "";
  useEffect(() => rememberOrgs(list.items), [list.items]);
  return (
    <>
      {searchable && (
        <div className="relative px-1 pb-1">
          <Search
            aria-hidden
            className="text-muted-foreground pointer-events-none absolute top-1/2 left-3.5 size-4 -translate-y-1/2"
          />
          <Input
            type="search"
            value={q}
            onChange={(event) => setQ(event.target.value)}
            // The menu's own typeahead and arrow-key navigation must not swallow typing.
            onKeyDown={(event) => event.stopPropagation()}
            aria-label={t("searchLabel")}
            placeholder={t("searchPlaceholder")}
            className="pl-9"
          />
        </div>
      )}
      <div className={MENU_LIST_CLASS}>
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
