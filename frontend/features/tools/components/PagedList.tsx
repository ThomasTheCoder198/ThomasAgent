"use client";

import { useTranslations } from "next-intl";
import { Fragment, useState, type ReactNode } from "react";

import { Pager, pagerKeyHandler } from "@/components/Pager";
import { Button } from "@/components/ui/Button";
import { Skeleton } from "@/components/ui/Skeleton";
import { usePagedList, type PageSource } from "@/hooks/usePagedList";
import { ApiError } from "@/lib/api/client";
import { TOOLS_PAGE_SIZE } from "../contract";

type Props<T> = {
  source: PageSource<T>;
  /** One ruled row; rendered inside the list's `<ul>`, so it returns an `<li>`. */
  row: (item: T) => ReactNode;
  getId: (item: T) => string;
  /** Shown when the first page is empty. */
  empty: ReactNode;
  /** Accessible name of the list region. */
  label: string;
  /** A placeholder shaped like one row. */
  skeleton?: ReactNode;
};

const defaultSkeleton = <Skeleton className="h-14 w-full" />;

function useToolsPage<T>(source: PageSource<T>) {
  const [requestId, setRequestId] = useState<string>();
  const list = usePagedList(async (cursor, signal) => {
    try {
      return await source(cursor, signal);
    } catch (error) {
      if (!signal.aborted) setRequestId(error instanceof ApiError ? error.requestId : undefined);
      throw error;
    }
  });
  return { list, requestId };
}

function PageFailure({ requestId, retry }: { requestId?: string; retry: () => void }) {
  const t = useTranslations("list");
  return (
    <div role="alert" className="text-muted-foreground flex flex-wrap items-center gap-x-2 px-2 py-3 text-sm">
      <span>{t("loadFailed")}</span>
      {requestId && <span className="font-mono text-xs">{requestId}</span>}
      <Button variant="link" size="sm" onClick={retry}>
        {t("retry")}
      </Button>
    </div>
  );
}

/**
 * One page of a Tools list over a cursor API, with the shared Pager under it. Remount it (change its `key`) to reload
 * from page one after a change the server made.
 */
export function PagedList<T>({ source, row, getId, empty, label, skeleton = defaultSkeleton }: Props<T>) {
  const t = useTranslations("list");
  const { list, requestId } = useToolsPage(source);
  const first = list.items.length === 0;
  const onKeyDown = pagerKeyHandler({
    canPrev: list.canPrev,
    canNext: list.canNext,
    onPrev: list.prev,
    onNext: list.next,
    loading: list.loading,
  });
  return (
    <div role="region" aria-label={label} onKeyDown={onKeyDown} aria-busy={list.loading}>
      {list.loading && first && (
        <div role="status" aria-label={t("loading")} className="flex flex-col gap-1">
          {Array.from({ length: TOOLS_PAGE_SIZE }, (_, i) => (
            <div key={i}>{skeleton}</div>
          ))}
        </div>
      )}
      {!list.loading && !list.failed && first && empty}
      {!first && (
        <ul className={"divide-divider divide-y border-y " + (list.loading ? "opacity-60" : "")}>
          {list.items.map((item) => (
            <Fragment key={getId(item)}>{row(item)}</Fragment>
          ))}
        </ul>
      )}
      {list.failed && <PageFailure requestId={requestId} retry={list.retry} />}
      <Pager
        page={list.page}
        canPrev={list.canPrev}
        canNext={list.canNext}
        onPrev={list.prev}
        onNext={list.next}
        loading={list.loading}
      />
    </div>
  );
}
