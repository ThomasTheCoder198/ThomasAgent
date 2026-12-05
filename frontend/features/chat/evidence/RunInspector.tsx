"use client";

import { useLocale, useTranslations } from "next-intl";
import { useState } from "react";

import { Button } from "@/components/ui/Button";
import { InlineAlert } from "@/components/ui/InlineAlert";
import { InspectorSkeleton } from "@/features/inspector/InspectorSkeleton";
import { InspectorWaterfall } from "@/features/inspector/InspectorWaterfall";
import { useInspection } from "@/features/inspector/useInspection";
import type { Locale } from "@/i18n/config";
import { ApiError } from "@/lib/api/client";
import { formatCost, formatSeconds, formatTokens } from "@/lib/format";
import { describeError } from "@/lib/notify";

import type { RunUsage } from "../contract";
import { MiniLine } from "../components/MiniLine";
import { runLines, totalDurationMs, type Station } from "../run-view";

type Props = {
  orgId: string;
  /** False while the panel is closed or another evidence tab is selected. */
  active: boolean;
  /** The run is still streaming: core's record is not final, so the station table stays the view. */
  live: boolean;
  stations: Station[];
  usage: RunUsage | undefined;
  runId: string | undefined;
};
type TableProps = Omit<Props, "orgId" | "live" | "active">;

function stationName(station: Station, chat: ReturnType<typeof useTranslations<"chat">>) {
  if (station.kind === "status") return station.label;
  if (station.kind === "steer") return chat("steerNote", { text: station.text });
  if (station.kind === "reasoning") return chat("thinking");
  return `${station.source} · ${station.title}`;
}

/** The live view: the whole route of one run with per-station timing; token and cost totals come from `data-usage`. */
function StationTable({ stations, usage, runId }: TableProps) {
  const t = useTranslations("evidence");
  const tChat = useTranslations("chat");
  const locale = useLocale();
  if (stations.length === 0) return <p className="text-muted-foreground p-4 text-sm">{t("noRun")}</p>;
  const seconds = (ms: number | undefined) =>
    ms === undefined ? "–" : tChat("seconds", { seconds: formatSeconds(ms, locale) });
  return (
    <div className="p-4">
      <div className="mb-4 flex items-center gap-3">
        <MiniLine lines={runLines(stations)} />
        {runId && <span className="tabular text-muted-foreground ml-auto text-xs">{runId}</span>}
      </div>
      <table className="w-full text-sm">
        <thead>
          <tr className="text-muted-foreground text-left text-xs">
            <th className="pb-2 font-medium">{t("station")}</th>
            <th className="pb-2 text-right font-medium">{t("duration")}</th>
          </tr>
        </thead>
        <tbody>
          {stations.map((station) => (
            <tr key={station.id} className="border-divider border-t">
              <td className="py-2 pr-4">{stationName(station, tChat)}</td>
              <td className="tabular text-muted-foreground py-2 text-right text-xs">
                {seconds(
                  station.kind === "reasoning" || station.kind === "tool" ? station.durationMs : undefined,
                )}
              </td>
            </tr>
          ))}
        </tbody>
        <tfoot className="tabular text-xs">
          <tr className="border-divider border-t font-semibold">
            <td className="pt-3">{t("total")}</td>
            <td className="pt-3 text-right">{seconds(usage?.durationMs ?? totalDurationMs(stations))}</td>
          </tr>
          {usage && (
            <tr className="text-muted-foreground">
              <td className="pt-1">
                {tChat("tokens", { count: formatTokens(usage.inputTokens + usage.outputTokens, locale) })}
              </td>
              <td className="pt-1 text-right">
                {typeof usage.costUsd === "number" && `${t("cost")} ${formatCost(usage.costUsd, locale)}`}
              </td>
            </tr>
          )}
        </tfoot>
      </table>
    </div>
  );
}

function LoadFailed({ error, onRetry }: { error: unknown; onRetry: () => void }) {
  const t = useTranslations("inspector");
  const common = useTranslations("common");
  const errors = useTranslations("errors");
  const locale = useLocale() as Locale;
  const requestId = error instanceof ApiError ? error.requestId : undefined;
  return (
    <div className="border-divider flex flex-col items-start gap-3 border-b p-4">
      <InlineAlert title={t("loadFailed")} detail={describeError(error, locale).title}>
        {requestId && (
          <p className="tabular text-muted-foreground mt-0.5 text-xs break-all">
            {errors("requestId", { id: requestId })}
          </p>
        )}
      </InlineAlert>
      <Button variant="outline" size="sm" onClick={onRetry}>
        {common("retry")}
      </Button>
    </div>
  );
}

/**
 * While the run streams the station table is the live view; once it has settled the Inspector shows core's
 * record of it (every step with time, cost and Phoenix link). If that read fails, the table stays under the error,
 * so the panel is never empty.
 */
export function RunInspector({ orgId, live, active, ...table }: Props) {
  const t = useTranslations("inspector");
  // An approval chain is several runs of one message: a chain link opens another of them. The choice belongs to the
  // message it was made on, so a different message (a new `runId` prop) starts from its own run again.
  const [followed, setFollowed] = useState<{ from: string | undefined; runId: string } | undefined>(
    undefined,
  );
  const shown = followed && followed.from === table.runId ? followed.runId : table.runId;
  const { state, reload } = useInspection(orgId, shown, active && !live);
  const openRun = (runId: string) => setFollowed({ from: table.runId, runId });
  if (state.status === "loading") return <InspectorSkeleton message={t("loading")} />;
  if (state.status === "ready")
    return (
      <InspectorWaterfall
        key={state.inspection.run.id}
        inspection={state.inspection}
        stations={table.stations}
        orgId={orgId}
        onReload={reload}
        onOpenRun={openRun}
      />
    );
  if (state.status === "updating")
    return (
      <InspectorWaterfall
        key={state.inspection.run.id}
        inspection={state.inspection}
        stations={table.stations}
        orgId={orgId}
        onReload={reload}
        onOpenRun={openRun}
        updating
      />
    );
  return (
    <>
      {state.status === "error" && <LoadFailed error={state.error} onRetry={reload} />}
      <StationTable {...table} />
    </>
  );
}
