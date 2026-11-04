"use client";

import { useTranslations } from "next-intl";
import type { ReactNode } from "react";

import { Button } from "@/components/ui/Button";
import { InlineAlert } from "@/components/ui/InlineAlert";
import { Skeleton } from "@/components/ui/Skeleton";

import type { Remote } from "./useConversations";

type Props<T> = {
  state: Remote<T>;
  onRetry: () => void;
  failedTitle: string;
  children: (data: T) => ReactNode;
};

const SKELETON_ROWS = 3;

/** Skeleton while loading, a recoverable error with the request id on failure. */
export function RemoteBoundary<T>({ state, onRetry, failedTitle, children }: Props<T>) {
  const t = useTranslations("widget.visitors");
  const common = useTranslations("common");
  if (state.status === "loading")
    return (
      <div role="status" aria-label={t("loading")} className="flex flex-col gap-3">
        {Array.from({ length: SKELETON_ROWS }, (_, i) => (
          <Skeleton key={i} className="h-12 w-full" />
        ))}
      </div>
    );
  if (state.status === "failed")
    return (
      <div className="flex flex-col gap-3">
        <InlineAlert title={failedTitle} detail={state.message}>
          {state.requestId && (
            <p className="tabular text-muted-foreground mt-0.5 text-xs break-all">
              {common("requestIdLabel")}: <span>{state.requestId}</span>
            </p>
          )}
        </InlineAlert>
        <Button variant="outline" className="self-start" onClick={onRetry}>
          {common("retry")}
        </Button>
      </div>
    );
  return <>{children(state.data)}</>;
}
