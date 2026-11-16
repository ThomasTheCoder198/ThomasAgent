"use client";

import { Loader2 } from "lucide-react";
import { usePathname } from "next/navigation";
import { useLocale, useTranslations } from "next-intl";
import {
  useEffect,
  useMemo,
  useRef,
  useState,
  useTransition,
  type KeyboardEvent,
  type RefObject,
} from "react";

import { ListStates } from "@/components/ListStates";
import { DropdownMenuItem } from "@/components/ui/DropdownMenu";
import { SearchField } from "@/components/ui/SearchField";
import { Skeleton } from "@/components/ui/Skeleton";
import { useCursorList } from "@/hooks/useCursorList";
import type { Locale } from "@/i18n/config";
import { PAGE_SIZE, type PageMeta } from "@/lib/pagination";
import { useNotify } from "@/lib/useNotify";

import { switchOrg } from "./actions";
import { listOrganizationsPage } from "./api";
import { switchTargetFor, type Organization } from "./contract";
import { rememberOrgs } from "./known-orgs";
import { OrgAvatar } from "./OrgAvatar";
import { OrgStatusLine } from "./OrgStatusDot";

type Props = {
  q: string;
  onQueryChange: (query: string) => void;
  /** The first page the server rendered. */
  initial: { items: Organization[]; page: PageMeta };
  currentId: string | undefined;
  /** Closes the menu once a pick is settled (landed, refused or failed). */
  onDone: () => void;
};

const MENU_LIST_CLASS = "scroll-quiet max-h-56 overflow-y-auto";
const DELETION_POLL_MS = 3000;
const CLEAR_SEARCH_LABEL = { en: "Clear search", vi: "X\u00f3a t\u00ecm ki\u1ebfm" } as const;
const getId = (org: Organization) => org.id;
const REDIRECT_DIGEST_PREFIX = "NEXT_REDIRECT";
const isRedirect = (err: unknown) =>
  typeof (err as { digest?: unknown } | null)?.digest === "string" &&
  (err as { digest: string }).digest.startsWith(REDIRECT_DIGEST_PREFIX);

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
export function OrgMenuList({ initial, currentId, q, onQueryChange: setQ, onDone }: Props) {
  const t = useTranslations("orgs");
  const common = useTranslations("common");
  const pathname = usePathname() ?? "";
  const notify = useNotify();
  const [switching, startSwitch] = useTransition();
  const [pickedId, setPickedId] = useState<string>();
  // A successful pick ends in `redirect`, which the caller sees as a rejection while the router already navigates;
  // a plain return means the org was refused.
  function pick(org: Organization) {
    if (org.id === currentId) return onDone();
    setPickedId(org.id);
    startSwitch(async () => {
      try {
        const refused = await switchOrg(org.id, switchTargetFor(pathname));
        notify.problem(
          t("switchFailed"),
          refused.requestId ? `${common("requestIdLabel")}: ${refused.requestId}` : undefined,
        );
      } catch (err) {
        if (!isRedirect(err)) notify.error(err);
      }
      onDone();
    });
  }
  const locale = useLocale() as Locale;
  const rowsRef = useRef<HTMLDivElement>(null);
  const fetchPage = useMemo(() => listOrganizationsPage(locale), [locale]);
  const list = useCursorList(fetchPage, { limit: PAGE_SIZE.orgSwitcher, q, initial, getId, loadMarginPx: 0 });
  const busy = list.status === "refreshing" || list.status === "loadingMore";
  const deleting = list.items.some((org) => org.ragxStatus === "deleting");
  useEffect(() => {
    if (!deleting) return;
    const timer = setInterval(list.reset, DELETION_POLL_MS);
    return () => clearInterval(timer);
  }, [deleting, list.reset]);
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
          <DropdownMenuItem
            key={org.id}
            disabled={org.ragxStatus === "deleting" || switching}
            className="min-h-12 gap-3 py-1.5"
            title={org.name}
            aria-current={org.id === currentId ? "true" : undefined}
            aria-busy={switching && org.id === pickedId}
            onSelect={(event) => {
              event.preventDefault(); // stays open while switching; the pick closes it when it is settled
              pick(org);
            }}
          >
            <OrgAvatar
              name={org.name}
              className={org.id === currentId ? "bg-foreground text-background" : "bg-foreground/10"}
            />
            <span className="min-w-0 flex-1">
              <span className="block truncate text-sm font-medium">{org.name}</span>
              <OrgStatusLine status={org.ragxStatus} />
            </span>
            {switching && org.id === pickedId && (
              <Loader2
                aria-hidden
                className="text-muted-foreground size-4 animate-spin motion-reduce:animate-none"
              />
            )}
          </DropdownMenuItem>
        ))}
        <ListStates
          showMoreSkeleton={false}
          status={list.status}
          count={list.items.length}
          requestId={list.requestId}
          onRetry={list.retry}
          sentinelRef={list.sentinelRef}
          skeleton={<Skeleton className="h-11 w-full" />}
          empty={<p className="text-muted-foreground px-3 py-3 text-sm">{t("noMatch")}</p>}
        />
      </div>
    </>
  );
}
