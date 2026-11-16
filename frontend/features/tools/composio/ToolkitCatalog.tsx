"use client";

import { useCallback, useEffect, useMemo, useState } from "react";
import { useLocale, useTranslations } from "next-intl";
import { useRouter } from "next/navigation";

import { SearchField } from "@/components/ui/SearchField";
import { SegmentedChoice } from "@/components/ui/SegmentedChoice";
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "@/components/ui/Select";
import { PagedList } from "../components/PagedList";
import { cursorSource } from "@/hooks/usePagedList";
import type { Locale } from "@/i18n/config";
import { LIST_SEARCH_DEBOUNCE_MS } from "@/lib/pagination";
import { useNotify } from "@/lib/useNotify";
import { Skeleton } from "@/components/ui/Skeleton";
import { composioToolkitsFetcher } from "../pages";
import { disconnectToolkit } from "./api";
import {
  COMPOSIO_ALL_CATEGORIES,
  COMPOSIO_CATALOG_PAGE_SIZE,
  COMPOSIO_CATEGORIES,
  COMPOSIO_SCOPES,
  type ComposioScope,
} from "./constants";
import { ToolkitRow } from "./ToolkitRow";
import type { ComposioToolkit, ComposioToolkitStatus } from "./types";
import { useToolkitConnect, type PendingConnect } from "./useToolkitConnect";

type Props = { orgId: string; enabledToolkits: string[]; maxToolkits: number };

const getId = (toolkit: ComposioToolkit) => toolkit.slug;

/** A state the page already knows (after Connect or Disconnect) replaces the one the loaded row carries. */
type Overrides = Record<string, ComposioToolkitStatus>;

function applyOverride(toolkit: ComposioToolkit, overrides: Overrides): ComposioToolkit {
  const known = overrides[toolkit.slug];
  return known ? { ...toolkit, state: known.state, accountLabel: known.accountLabel } : toolkit;
}

function useDebouncedSearch(value: string) {
  const [search, setSearch] = useState(value);
  useEffect(() => {
    if (value === search) return;
    const timeout = window.setTimeout(() => setSearch(value), LIST_SEARCH_DEBOUNCE_MS);
    return () => window.clearTimeout(timeout);
  }, [value, search]);
  return search;
}

function CatalogList({
  orgId,
  scope,
  category,
  q,
  overrides,
  enabledToolkits,
  maxToolkits,
  onChanged,
  pending,
  connect,
  cancel,
}: Props & {
  scope: ComposioScope;
  category: string;
  q: string;
  overrides: Overrides;
  enabledToolkits: string[];
  maxToolkits: number;
  onChanged: (slug: string, status: ComposioToolkitStatus) => void;
  /** The Connect in flight lives above the list, so changing search, scope or category does not cancel it. */
  pending: PendingConnect | null;
  connect: ReturnType<typeof useToolkitConnect>["connect"];
  cancel: () => void;
}) {
  const t = useTranslations("composio");
  const locale = useLocale() as Locale;
  const notify = useNotify();
  const fetchPage = useMemo(
    () =>
      composioToolkitsFetcher(orgId, locale, {
        category: category === COMPOSIO_ALL_CATEGORIES ? undefined : category,
        connected: scope === "connected",
      }),
    [orgId, locale, category, scope],
  );
  const source = useMemo(() => cursorSource(fetchPage, COMPOSIO_CATALOG_PAGE_SIZE, q), [fetchPage, q]);

  const disconnect = useCallback(
    async (slug: string) => {
      try {
        await disconnectToolkit(orgId, slug, locale);
      } catch (error) {
        notify.error(error);
        throw error;
      }
      onChanged(slug, { state: "available" });
      notify.success(t("disconnectedToast"));
    },
    [orgId, locale, notify, onChanged, t],
  );

  const connectOne = useCallback(
    (slug: string, requiresAuthorization: boolean, status: ComposioToolkitStatus) => {
      if (!enabledToolkits.includes(slug) && enabledToolkits.length >= maxToolkits) {
        notify.error(t("toolkitLimitReached", { count: enabledToolkits.length, max: maxToolkits }));
        return;
      }
      void connect(slug, requiresAuthorization, status);
    },
    [connect, enabledToolkits, maxToolkits, notify, t],
  );

  return (
    <PagedList
      source={source}
      getId={getId}
      label={t("catalog")}
      skeleton={<Skeleton className="h-16 w-full" />}
      empty={
        <p className="text-muted-foreground py-6 text-sm">
          {t(scope === "connected" && !q.trim() ? "noneConnected" : "noMatch")}
        </p>
      }
      row={(item) => {
        const toolkit = applyOverride(item, overrides);
        return (
          <ToolkitRow
            toolkit={toolkit}
            pending={pending}
            onConnect={connectOne}
            onCancel={cancel}
            onDisconnect={disconnect}
          />
        );
      }}
    />
  );
}

/**
 * The toolkit catalog: search (by name, any part), a scope (all or the org's connected ones), a category, then one
 * flat list with a shared cursor pager. A change of search, scope or category restarts the list; a state change
 * from Connect or Disconnect is applied to the loaded row at once and the page's enabled count refreshed.
 */
export function ToolkitCatalog({ orgId, enabledToolkits, maxToolkits }: Props) {
  const t = useTranslations("composio");
  const common = useTranslations("common");
  const router = useRouter();
  const [q, setQ] = useState("");
  const search = useDebouncedSearch(q.trim());
  const [scope, setScope] = useState<ComposioScope>("all");
  const [category, setCategory] = useState<string>(COMPOSIO_ALL_CATEGORIES);
  const [overrides, setOverrides] = useState<Overrides>({});
  const [revision, setRevision] = useState(0);
  const onChanged = useCallback(
    (slug: string, status: ComposioToolkitStatus) => {
      setOverrides((current) => ({ ...current, [slug]: status }));
      setRevision((current) => current + 1);
      router.refresh();
    },
    [router],
  );
  const { pending, connect, cancel } = useToolkitConnect({ orgId, onChanged });
  return (
    <div className="min-w-0 space-y-3">
      <div className="flex flex-wrap items-center gap-3">
        <SearchField
          framed
          value={q}
          onValueChange={setQ}
          clearLabel={common("clearSearch")}
          aria-label={t("searchLabel")}
          placeholder={t("searchPlaceholder")}
          className="h-10 min-w-48 flex-1 basis-64 max-md:h-11 [&_input]:h-full [&_input]:max-md:min-h-0"
        />
        <Select value={category} onValueChange={setCategory}>
          <SelectTrigger aria-label={t("categoryLabel")} className="min-w-44 max-sm:w-full">
            <SelectValue />
          </SelectTrigger>
          <SelectContent>
            <SelectItem value={COMPOSIO_ALL_CATEGORIES}>{t("allCategories")}</SelectItem>
            {COMPOSIO_CATEGORIES.map((id) => (
              <SelectItem key={id} value={id}>
                {t("categories." + id)}
              </SelectItem>
            ))}
          </SelectContent>
        </Select>
        <SegmentedChoice
          legend={t("scopeLabel")}
          hideLegend
          value={scope}
          onChange={setScope}
          options={COMPOSIO_SCOPES.map((value) => ({ value, label: t("scope." + value) }))}
          className="w-full sm:w-auto"
        />
      </div>
      <CatalogList
        key={scope + "|" + category + "|" + search + "|" + revision}
        orgId={orgId}
        scope={scope}
        category={category}
        q={search}
        overrides={overrides}
        enabledToolkits={enabledToolkits}
        maxToolkits={maxToolkits}
        onChanged={onChanged}
        pending={pending}
        connect={connect}
        cancel={cancel}
      />
    </div>
  );
}
