"use client";

import { MoreHorizontal, Pencil, Trash2 } from "lucide-react";
import { useLocale, useTranslations } from "next-intl";
import { useRef, useState, type RefObject } from "react";

import { Pager, pagerKeyHandler } from "@/components/Pager";
import { Badge } from "@/components/ui/Badge";
import { Button } from "@/components/ui/Button";
import { useCan } from "@/lib/permissions/useCan";
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuTrigger,
} from "@/components/ui/DropdownMenu";
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from "@/components/ui/Table";
import type { McpKey } from "@/lib/core/types";
import { formatCost, formatDateTime } from "@/lib/format";

import { MCP_EXPIRING_SOON_DAYS, MCP_KEYS_PAGE_SIZE } from "../contract";

const DAY_MS = 86_400_000;

type Props = {
  keys: McpKey[];
  /** `opener` is the row's ⋯ button, where focus returns when the dialog closes. */
  onEdit: (key: McpKey, opener: RefObject<HTMLElement | null>) => void;
  onRevoke: (key: McpKey, opener: RefObject<HTMLElement | null>) => void;
};

/** "16/11, 22:02": the day and time without the year; the full stamp is the cell's tooltip. */
const compactDateTime = (iso: string, locale: string) =>
  new Intl.DateTimeFormat(locale, {
    day: "2-digit",
    month: "2-digit",
    hour: "2-digit",
    minute: "2-digit",
  }).format(new Date(iso));

/** `dd/mm`, whatever separator the locale would pick. */
const shortDate = (iso: string, locale: string) => {
  const parts = new Intl.DateTimeFormat(locale, { day: "2-digit", month: "2-digit" }).formatToParts(
    new Date(iso),
  );
  const part = (type: string) => parts.find((p) => p.type === type)?.value ?? "";
  return `${part("day")}/${part("month")}`;
};

function StatusBadge({ mcpKey, now }: { mcpKey: McpKey; now: number }) {
  const t = useTranslations("mcpServer.status");
  const locale = useLocale();
  if (mcpKey.status === "revoked") return <Badge variant="destructive">{t("revoked")}</Badge>;
  const at = mcpKey.expiresAt;
  if (mcpKey.status === "expired" && at)
    return <Badge variant="warning">{t("expired", { date: shortDate(at, locale) })}</Badge>;
  if (at && new Date(at).getTime() - now <= MCP_EXPIRING_SOON_DAYS * DAY_MS)
    return <Badge variant="warning">{t("expiresSoon", { date: shortDate(at, locale) })}</Badge>;
  return <Badge variant="success">{t("active")}</Badge>;
}

function RowMenu({ mcpKey, onEdit, onRevoke }: { mcpKey: McpKey } & Pick<Props, "onEdit" | "onRevoke">) {
  const t = useTranslations("mcpServer");
  const opener = useRef<HTMLButtonElement>(null);
  const canEdit = useCan("mcp_keys.update");
  const canRevoke = useCan("mcp_keys.delete");
  if (!canEdit && !canRevoke) return null;
  return (
    <DropdownMenu>
      <DropdownMenuTrigger asChild>
        <Button
          ref={opener}
          variant="ghost"
          size="icon-sm"
          aria-label={t("rowActions", { name: mcpKey.name })}
        >
          <MoreHorizontal aria-hidden />
        </Button>
      </DropdownMenuTrigger>
      <DropdownMenuContent align="end">
        {canEdit && (
          <DropdownMenuItem onSelect={() => onEdit(mcpKey, opener)}>
            <Pencil aria-hidden />
            {t("edit")}
          </DropdownMenuItem>
        )}
        {canRevoke && (
          <DropdownMenuItem variant="destructive" onSelect={() => onRevoke(mcpKey, opener)}>
            <Trash2 aria-hidden />
            {t("revoke")}
          </DropdownMenuItem>
        )}
      </DropdownMenuContent>
    </DropdownMenu>
  );
}

/** The keys as a ruled table, 10 to a page; a revoked key has no menu. */
export function KeyTable({ keys, onEdit, onRevoke }: Props) {
  const t = useTranslations("mcpServer");
  const locale = useLocale();
  const [now] = useState(() => Date.now());
  const [requested, setPage] = useState(0);
  const pages = Math.max(1, Math.ceil(keys.length / MCP_KEYS_PAGE_SIZE));
  const page = Math.min(requested, pages - 1);
  const visible = keys.slice(page * MCP_KEYS_PAGE_SIZE, (page + 1) * MCP_KEYS_PAGE_SIZE);
  const pager = {
    canPrev: page > 0,
    canNext: page + 1 < pages,
    onPrev: () => setPage(page - 1),
    onNext: () => setPage(page + 1),
  };
  return (
    <div role="region" aria-label={t("keysTitle")} onKeyDown={pagerKeyHandler(pager)}>
      <Table aria-label={t("keysTitle")}>
        <TableHeader>
          <TableRow>
            <TableHead className="px-2">{t("colName")}</TableHead>
            <TableHead className="px-2">{t("colKey")}</TableHead>
            <TableHead className="px-2 text-right">{t("colToday")}</TableHead>
            <TableHead className="hidden px-2 text-right sm:table-cell">{t("colLastUsed")}</TableHead>
            <TableHead className="w-0 px-0">
              <span className="sr-only">{t("colActions")}</span>
            </TableHead>
          </TableRow>
        </TableHeader>
        <TableBody>
          {visible.map((key) => (
            <TableRow key={key.id}>
              <TableCell className="min-w-0 px-2">
                <span className="max-w-name block font-medium break-words">{key.name}</span>
                <span className="mt-1 block">
                  <StatusBadge mcpKey={key} now={now} />
                </span>
              </TableCell>
              <TableCell className="tabular px-2 text-xs whitespace-nowrap">{key.keyPrefix}…</TableCell>
              <TableCell className="px-2 text-right">
                <span className="tabular block">{key.callsToday}</span>
                <span className="text-muted-foreground text-caption block whitespace-nowrap">
                  {key.spendTodayUsd === undefined ? "" : formatCost(key.spendTodayUsd, locale)}
                </span>
                <span className="text-muted-foreground text-caption block whitespace-nowrap">
                  {key.dailyCapUsd === null
                    ? t("noCap")
                    : t("capOf", { cap: formatCost(key.dailyCapUsd, locale) })}
                </span>
              </TableCell>
              <TableCell className="text-muted-foreground text-caption hidden px-2 text-right whitespace-nowrap sm:table-cell">
                {key.lastUsedAt ? (
                  <time dateTime={key.lastUsedAt} title={formatDateTime(key.lastUsedAt, locale)}>
                    {compactDateTime(key.lastUsedAt, locale)}
                  </time>
                ) : (
                  t("neverUsed")
                )}
              </TableCell>
              <TableCell className="px-0 text-right">
                {key.status !== "revoked" && <RowMenu mcpKey={key} onEdit={onEdit} onRevoke={onRevoke} />}
              </TableCell>
            </TableRow>
          ))}
        </TableBody>
      </Table>
      <Pager page={page + 1} {...pager} />
    </div>
  );
}
