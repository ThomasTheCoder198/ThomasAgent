"use client";

import { useTranslations } from "next-intl";
import type { ReactNode } from "react";

import { Button } from "@/components/ui/Button";
import { Skeleton } from "@/components/ui/Skeleton";
import type { CursorListStatus } from "@/hooks/useCursorList";
import { LIST_SKELETON_ROWS } from "@/lib/pagination";

type Props = {
  status: CursorListStatus;
  /** Rows loaded so far. */
  count: number;
  requestId?: string;
  onRetry: () => void;
  /** Shown instead of rows when a finished load has none. */
  empty?: ReactNode;
  /** A placeholder shaped like one row; defaults to a 40px bar. */
  skeleton?: ReactNode;
  /** The sentinel callback ref from `useCursorList`; put it after the last row. */
  sentinelRef?: (node: Element | null) => void;
};

const defaultRow = <Skeleton className="h-10 w-full" />;

/**
 * What follows the rows of a `useCursorList`: skeleton rows while loading (5 for the first page, 2 for more), an
 * inline retry row on error (the loaded rows stay), the sentinel, and nothing at the end.
 */
export function ListStates({
  status,
  count,
  requestId,
  onRetry,
  empty,
  skeleton = defaultRow,
  sentinelRef,
}: Props) {
  const t = useTranslations("list");
  const rows =
    status === "loading" ? LIST_SKELETON_ROWS.first : status === "loadingMore" ? LIST_SKELETON_ROWS.more : 0;
  return (
    <>
      {status === "end" && count === 0 && empty}
      {rows > 0 && (
        <div role="status" aria-label={t("loading")} className="flex flex-col gap-1">
          {Array.from({ length: rows }, (_, i) => (
            <div key={i}>{skeleton}</div>
          ))}
        </div>
      )}
      {status === "error" && (
        <div
          role="alert"
          className="text-muted-foreground flex flex-wrap items-center gap-x-2 px-2 py-2 text-sm"
        >
          <span>{t("loadFailed")}</span>
          {requestId && <span className="font-mono text-xs">{t("requestId", { id: requestId })}</span>}
          <Button variant="link" size="sm" onClick={onRetry}>
            {t("retry")}
          </Button>
        </div>
      )}
      {sentinelRef && <div ref={sentinelRef} aria-hidden className="h-px" />}
    </>
  );
}
