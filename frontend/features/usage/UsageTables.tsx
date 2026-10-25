"use client";

import { useLocale, useTranslations } from "next-intl";
import type { ReactNode } from "react";

import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from "@/components/ui/Table";
import type { UsageSummary } from "@/lib/core/types";
import { cn } from "@/lib/cn";
import { formatPercent, formatTokens } from "@/lib/format";

import { costLabel, NO_FIGURE } from "./cost-label";

/** Numbers line up on the right, in mono (machine-produced data). */
const NUMBER_CELL = "tabular text-right";

function TableSection({ title, children }: { title: string; children: ReactNode }) {
  return (
    <section className="min-w-0">
      <h2 className="mb-2 text-lg font-semibold tracking-tight">{title}</h2>
      {children}
    </section>
  );
}

function useCost(unpricedCalls: number) {
  const locale = useLocale();
  const t = useTranslations("common");
  return (row: { costUsd: number; calls: number }) => costLabel(row, unpricedCalls, locale, t("costUnknown"));
}

function ByModel({ rows, unpricedCalls }: { rows: UsageSummary["byModel"]; unpricedCalls: number }) {
  const t = useTranslations("usage");
  const locale = useLocale();
  const cost = useCost(unpricedCalls);
  return (
    <TableSection title={t("byModel")}>
      <Table aria-label={t("byModel")}>
        <TableHeader>
          <TableRow>
            <TableHead>{t("colModel")}</TableHead>
            <TableHead className="text-right">{t("colCost")}</TableHead>
            <TableHead className="text-right">{t("colCalls")}</TableHead>
            <TableHead className="hidden text-right sm:table-cell">{t("colErrors")}</TableHead>
            <TableHead className="hidden text-right sm:table-cell">{t("colP95")}</TableHead>
          </TableRow>
        </TableHeader>
        <TableBody>
          {rows.map((row) => (
            <TableRow key={`${row.provider}/${row.modelRef}`}>
              <TableCell className="min-w-0">
                <span
                  className="tabular block max-w-[28ch] truncate text-[0.8125rem] font-medium"
                  title={row.modelRef}
                >
                  {row.modelRef}
                </span>
                <span className="text-muted-foreground text-[0.8125rem]">{row.provider}</span>
              </TableCell>
              <TableCell className={NUMBER_CELL}>{cost(row)}</TableCell>
              <TableCell className={NUMBER_CELL}>{formatTokens(row.calls, locale)}</TableCell>
              <TableCell className={cn(NUMBER_CELL, "hidden sm:table-cell")}>
                {formatTokens(row.errorCalls, locale)}
              </TableCell>
              <TableCell
                className={cn(NUMBER_CELL, "hidden sm:table-cell")}
              >{`${formatTokens(row.p95DurationMs, locale)} ms`}</TableCell>
            </TableRow>
          ))}
        </TableBody>
      </Table>
    </TableSection>
  );
}

function ByRole({ rows, unpricedCalls }: { rows: UsageSummary["byRole"]; unpricedCalls: number }) {
  const t = useTranslations("usage");
  const locale = useLocale();
  const cost = useCost(unpricedCalls);
  return (
    <TableSection title={t("byRole")}>
      <Table aria-label={t("byRole")}>
        <TableHeader>
          <TableRow>
            <TableHead>{t("colRole")}</TableHead>
            <TableHead className="text-right">{t("colCost")}</TableHead>
            <TableHead className="text-right">{t("colCalls")}</TableHead>
          </TableRow>
        </TableHeader>
        <TableBody>
          {rows.map((row) => (
            <TableRow key={row.role}>
              <TableCell className="tabular text-[0.8125rem] font-medium">{row.role}</TableCell>
              <TableCell className={NUMBER_CELL}>{cost(row)}</TableCell>
              <TableCell className={NUMBER_CELL}>{formatTokens(row.calls, locale)}</TableCell>
            </TableRow>
          ))}
        </TableBody>
      </Table>
    </TableSection>
  );
}

function ByTool({ rows }: { rows: UsageSummary["toolErrorRate"] }) {
  const t = useTranslations("usage");
  const locale = useLocale();
  return (
    <TableSection title={t("byTool")}>
      <Table aria-label={t("byTool")}>
        <TableHeader>
          <TableRow>
            <TableHead>{t("colTool")}</TableHead>
            <TableHead className="text-right">{t("colCalls")}</TableHead>
            <TableHead className="text-right">{t("colErrors")}</TableHead>
            <TableHead className="text-right">{t("colRate")}</TableHead>
          </TableRow>
        </TableHeader>
        <TableBody>
          {rows.map((row) => (
            <TableRow key={row.tool}>
              <TableCell className="tabular text-[0.8125rem] font-medium">{row.tool}</TableCell>
              <TableCell className={NUMBER_CELL}>{formatTokens(row.calls, locale)}</TableCell>
              <TableCell className={NUMBER_CELL}>{formatTokens(row.errors, locale)}</TableCell>
              <TableCell className={NUMBER_CELL}>
                {row.calls === 0 ? NO_FIGURE : `${formatPercent(row.errors / row.calls, locale)}%`}
              </TableCell>
            </TableRow>
          ))}
        </TableBody>
      </Table>
    </TableSection>
  );
}

/** Where the money went, by model and role, and how often tools failed. A table with no rows is not drawn. */
export function UsageTables({ summary }: { summary: UsageSummary }) {
  const { byModel, byRole, toolErrorRate, unpricedCalls } = summary;
  return (
    <div className="flex flex-col gap-8">
      {byModel.length > 0 && <ByModel rows={byModel} unpricedCalls={unpricedCalls} />}
      {(byRole.length > 0 || toolErrorRate.length > 0) && (
        <div className="grid gap-8 lg:grid-cols-2">
          {byRole.length > 0 && <ByRole rows={byRole} unpricedCalls={unpricedCalls} />}
          {toolErrorRate.length > 0 && <ByTool rows={toolErrorRate} />}
        </div>
      )}
    </div>
  );
}
