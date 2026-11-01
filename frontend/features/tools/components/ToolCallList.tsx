"use client";
import { useState } from "react";
import { useFormatter, useLocale, useTranslations } from "next-intl";
import { Button } from "@/components/ui/Button";
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from "@/components/ui/Table";
import type { Locale } from "@/i18n/config";
import type { ToolCall } from "@/lib/core/types";
import { useNotify } from "@/lib/useNotify";
import { listToolCalls } from "../api";
const STATUS_COLUMN = 2;
type NextPage = Awaited<ReturnType<typeof listToolCalls>>;
type Props = {
  orgId: string;
  appId: string;
  rows: ToolCall[];
  cursor?: string | null;
  fetchMore?: (cursor: string) => Promise<NextPage>;
};
const STATUSES = ["success", "error", "denied", "expired", "cancelled", "superseded", "rejected"] as const;
export function ToolCallList({ orgId, appId, rows, cursor: initialCursor, fetchMore }: Props) {
  const t = useTranslations("tools"),
    locale = useLocale() as Locale,
    format = useFormatter(),
    notify = useNotify();
  const [items, setItems] = useState(rows),
    [cursor, setCursor] = useState(initialCursor),
    [pending, setPending] = useState(false),
    [failed, setFailed] = useState(false);
  async function more() {
    if (!cursor || pending) return;
    setPending(true);
    setFailed(false);
    try {
      const next = await (fetchMore ? fetchMore(cursor) : listToolCalls(orgId, { appId, cursor }, locale));
      setItems((previous) => [
        ...previous,
        ...next.data.filter((row) => !previous.some((old) => old.id === row.id)),
      ]);
      setCursor(next.page.cursor);
    } catch (error) {
      setFailed(true);
      notify.error(error);
    } finally {
      setPending(false);
    }
  }
  const labels = [t("time"), t("tool"), t("status"), t("duration"), t("approval"), t("errorCode")];
  const cells = (row: ToolCall) => [
    format.dateTime(new Date(row.at), { dateStyle: "short", timeStyle: "short" }),
    row.tool,
    t(`statuses.${STATUSES.find((status) => status === row.status) ?? "unknown"}`),
    row.durationMs == null ? t("unavailable") : `${row.durationMs} ms`,
    row.approvalId || t("none"),
    row.errorCode || t("none"),
  ];
  if (!items.length) return <p className="text-muted-foreground py-6">{t("noCalls")}</p>;
  return (
    <>
      <div className="hidden md:block">
        <Table>
          <TableHeader>
            <TableRow>
              {labels.map((label) => (
                <TableHead key={label}>{label}</TableHead>
              ))}
            </TableRow>
          </TableHeader>
          <TableBody>
            {items.map((row) => (
              <TableRow key={row.id}>
                {cells(row).map((value, index) => (
                  <TableCell
                    key={index}
                    className={
                      index === STATUS_COLUMN
                        ? "text-sm"
                        : "max-w-48 font-mono text-xs break-all whitespace-normal"
                    }
                  >
                    {value}
                  </TableCell>
                ))}
              </TableRow>
            ))}
          </TableBody>
        </Table>
      </div>
      <ul className="divide-border divide-y md:hidden">
        {items.map((row) => (
          <li key={row.id} className="py-4">
            <dl className="grid gap-2">
              {cells(row).map((value, index) => (
                <div key={index} className="flex min-w-0 flex-wrap justify-between gap-x-4 gap-y-1">
                  <dt className="text-muted-foreground text-sm">{labels[index]}</dt>
                  <dd
                    className={index === STATUS_COLUMN ? "text-sm" : "max-w-full font-mono text-xs break-all"}
                  >
                    {value}
                  </dd>
                </div>
              ))}
            </dl>
          </li>
        ))}
      </ul>
      {failed && (
        <p role="alert" className="text-destructive mt-4 text-sm">
          {t("loadFailed")}
        </p>
      )}
      {cursor && (
        <Button variant="outline" className="mt-4" pending={pending} onClick={() => void more()}>
          {t(failed ? "retry" : "loadMore")}
        </Button>
      )}
    </>
  );
}
