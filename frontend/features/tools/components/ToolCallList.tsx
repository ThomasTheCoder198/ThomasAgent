"use client";

import { useFormatter, useLocale, useTranslations } from "next-intl";

import type { Locale } from "@/i18n/config";
import type { ToolCall } from "@/lib/core/types";
import { toolCallsSource } from "../pages";
import { PagedList } from "./PagedList";

const STATUSES = ["success", "error", "denied", "expired", "cancelled", "superseded", "rejected"] as const;

/** An App's recent calls, newest first, five per page. Metadata only, never inputs or outputs. */
export function ToolCallList({ orgId, appId }: { orgId: string; appId: string }) {
  const t = useTranslations("tools"),
    locale = useLocale() as Locale,
    format = useFormatter();
  const details = (row: ToolCall) => [
    [t("duration"), row.durationMs == null ? t("unavailable") : `${row.durationMs} ms`],
    [t("approval"), row.approvalId || t("none")],
    [t("errorCode"), row.errorCode || t("none")],
  ];
  return (
    <PagedList
      label={t("calls")}
      source={toolCallsSource(orgId, appId, locale)}
      getId={(row) => row.id}
      empty={<p className="text-muted-foreground py-6">{t("noCalls")}</p>}
      row={(row) => (
        <li className="min-w-0 py-3">
          <div className="flex min-w-0 flex-wrap items-baseline justify-between gap-x-4 gap-y-1">
            <span className="truncate font-mono text-sm" title={row.tool}>
              {row.tool}
            </span>
            <span className="text-sm">
              {t(`statuses.${STATUSES.find((status) => status === row.status) ?? "unknown"}`)}
              <time dateTime={row.at} className="text-muted-foreground ml-3 font-mono text-xs">
                {format.dateTime(new Date(row.at), { dateStyle: "short", timeStyle: "short" })}
              </time>
            </span>
          </div>
          <dl className="text-muted-foreground flex flex-wrap gap-x-6 gap-y-1 text-xs">
            {details(row).map(([label, value]) => (
              <div key={label} className="flex min-w-0 gap-2">
                <dt>{label}</dt>
                <dd className="truncate font-mono" title={value}>
                  {value}
                </dd>
              </div>
            ))}
          </dl>
        </li>
      )}
    />
  );
}
