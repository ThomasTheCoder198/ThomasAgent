"use client";

import { useLocale, useTranslations } from "next-intl";

import { Button } from "@/components/ui/Button";
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from "@/components/ui/Table";
import type { WidgetVisitor } from "@/lib/core/types";
import { formatCost, formatDateTime } from "@/lib/format";

import { visitorLabel } from "./label";
import { RemoteBoundary } from "./RemoteBoundary";
import type { VisitorPages } from "./useVisitorPages";

type Props = {
  state: VisitorPages;
  onOpen: (visitor: WidgetVisitor) => void;
  onMore: () => void;
  onRetry: () => void;
};

export function VisitorList({ state, onOpen, onMore, onRetry }: Props) {
  const t = useTranslations("widget.visitors");
  const locale = useLocale();

  if (state.status !== "ready")
    return (
      <RemoteBoundary state={state} onRetry={onRetry} failedTitle={t("loadFailed")}>
        {() => null}
      </RemoteBoundary>
    );
  if (state.items.length === 0 && !state.nextCursor)
    return <p className="text-muted-foreground text-sm">{t("empty")}</p>;

  return (
    <div className="flex flex-col gap-4">
      <Table aria-label={t("title")}>
        <TableHeader>
          <TableRow>
            <TableHead>{t("colVisitor")}</TableHead>
            <TableHead className="text-right">{t("colConversations")}</TableHead>
            <TableHead className="text-right">{t("colSpend")}</TableHead>
            <TableHead className="hidden text-right sm:table-cell">{t("colLastSeen")}</TableHead>
          </TableRow>
        </TableHeader>
        <TableBody>
          {state.items.map((v) => {
            const label = visitorLabel(v);
            // The email is a second line only when the name already took the first.
            const secondary = v.name ? v.email : null;
            return (
              <TableRow key={v.id}>
                <TableCell className="min-w-0">
                  <Button
                    variant="link"
                    className="max-w-name h-auto min-h-11 justify-start p-0 text-left break-all whitespace-normal md:min-h-0"
                    aria-label={t("open", { visitor: label })}
                    onClick={() => onOpen(v)}
                  >
                    <span className={v.name || v.email ? "font-medium" : "tabular"}>{label}</span>
                  </Button>
                  {secondary && (
                    <span className="text-muted-foreground text-caption block break-all">{secondary}</span>
                  )}
                </TableCell>
                <TableCell className="tabular text-right">{v.conversationCount}</TableCell>
                <TableCell className="tabular text-right">
                  {v.spendUsd === undefined ? "" : formatCost(v.spendUsd, locale)}
                </TableCell>
                <TableCell className="text-muted-foreground text-caption hidden text-right sm:table-cell">
                  {formatDateTime(v.lastSeenAt, locale)}
                </TableCell>
              </TableRow>
            );
          })}
        </TableBody>
      </Table>
      {state.nextCursor && (
        <Button variant="outline" className="self-start" pending={state.loadingMore} onClick={onMore}>
          {t("loadMore")}
        </Button>
      )}
    </div>
  );
}
