"use client";

import { BookOpen, Brain } from "lucide-react";
import { useLocale, useTranslations } from "next-intl";

import { lineIcons } from "@/components/lineIcons";
import { lineBg, type Line } from "@/components/lines";
import { cn } from "@/lib/cn";
import { formatSeconds } from "@/lib/format";

import { KB_TOOLS } from "../contract";
import type { ReasoningStation, StatusStation, ToolStation, WorkStep } from "../run-view";
import { ApprovalSign, type ApprovalDecision } from "./ApprovalSign";
import { NarrationNote } from "./NarrationNote";
import { ReasoningBody, ToolBody, ToolLabel } from "./StationContent";
import { StationMarker } from "./StationMarker";

function stationLine(station: WorkStep): Line {
  return station.kind === "tool" ? station.line : "model";
}

function SteerNote({ text }: { text: string }) {
  const t = useTranslations("chat");
  return (
    <p className="text-muted-foreground text-caption flex min-h-7 items-center">{t("steerNote", { text })}</p>
  );
}

const iconClass = "text-muted-foreground size-4 shrink-0";

function StationIcon({ station }: { station: ToolStation | ReasoningStation | StatusStation }) {
  if (station.kind !== "tool") return <Brain aria-hidden className={iconClass} />;
  if (station.name === KB_TOOLS.readSection) return <BookOpen aria-hidden className={iconClass} />;
  const Icon = lineIcons[station.line];
  return <Icon aria-hidden className={iconClass} />;
}

function markerTone(station: WorkStep) {
  if (station.kind === "steer") return "note";
  if (station.kind !== "tool") return "default";
  if (station.state === "error") return "error";
  if (station.state === "denied") return "muted";
  if (station.state === "awaiting") return "awaiting";
  return "default";
}

function StationHeading({
  station,
  live,
}: {
  station: ToolStation | ReasoningStation | StatusStation;
  live: boolean;
}) {
  const t = useTranslations("chat");
  const locale = useLocale();
  const duration = station.kind === "status" ? undefined : station.durationMs;
  let label;
  if (station.kind === "status") label = station.label;
  else if (station.kind === "reasoning") label = live ? t("thinkingLive") : t("thinking");
  else label = <ToolLabel station={station} />;
  return (
    <div className={cn("flex min-h-7 items-center gap-2 text-sm", live && "font-semibold")}>
      <StationIcon station={station} />
      <span className="min-w-0">{label}</span>
      {duration !== undefined && !live && (
        <span className="tabular text-muted-foreground ml-auto shrink-0 pl-2 text-xs">
          {t("seconds", { seconds: formatSeconds(duration, locale) })}
        </span>
      )}
    </div>
  );
}

/** A pending call, and one that was closed without running, keep their sign: the record of what was asked and why it ended. */
const hasSign = (station: ToolStation) => station.state === "awaiting" || station.closedReason !== undefined;

type StationBodyProps = {
  station: WorkStep;
  live: boolean;
  onDecide: (decision: ApprovalDecision) => void;
  deciding?: boolean;
  clampLive?: boolean;
};

function StationBody({ station, live, onDecide, deciding, clampLive }: StationBodyProps) {
  if (station.kind === "steer") return <SteerNote text={station.text} />;
  if (station.kind === "narration") return <NarrationNote text={station.text} />;
  return (
    <>
      <StationHeading station={station} live={live} />
      {station.kind === "reasoning" && station.text && (
        <ReasoningBody station={{ ...station, live }} clamp={clampLive && live} />
      )}
      {station.kind === "tool" && hasSign(station) && (
        <ApprovalSign station={station} onDecide={onDecide} disabled={deciding} />
      )}
      {station.kind === "tool" && !hasSign(station) && <ToolBody station={station} />}
    </>
  );
}

/**
 * The model is working and nothing on the line is live yet. A transient station of the model's own line, never part
 * of the stored message; it mounts once per wait, so the polite announcement is read once.
 */
function ThinkingStop() {
  const t = useTranslations("chat");
  return (
    <li className="animate-rise grid grid-cols-[1.75rem_1fr] gap-x-3">
      <span aria-hidden className="grid h-7 place-items-center">
        <StationMarker line="model" live />
      </span>
      <div role="status" aria-live="polite" className="flex min-h-7 min-w-0 items-center gap-2 text-sm">
        <Brain aria-hidden className={iconClass} />
        <span className="font-semibold">{t("thinkingLive")}</span>
      </div>
    </li>
  );
}

type RunLineProps = {
  stations: WorkStep[];
  /** The id of the station that is streaming right now, if any. */
  liveId?: string;
  /** Draw the thinking stop after the last station. */
  thinking?: boolean;
  onDecide: (decision: ApprovalDecision) => void;
  deciding?: boolean;
  /** Live reasoning text clamps to two lines (the folded live view); the full trail shows it whole. */
  clampLive?: boolean;
};

function isLive(station: WorkStep, liveId: string | undefined) {
  if (station.id !== liveId) return false;
  return station.kind !== "tool" || station.state === "running";
}

/**
 * The signature move: the agent's work as a vertical line in the message gutter, one station per streamed
 * part. Each station is its own two-column grid (marker + stem | content), so the stem always reaches the
 * next marker however tall the content grows.
 */
export function RunLine({ stations, liveId, thinking = false, onDecide, deciding, clampLive }: RunLineProps) {
  return (
    <ol className="mb-4">
      {stations.map((station, index) => {
        const line = stationLine(station);
        const live = isLive(station, liveId);
        const last = index === stations.length - 1 && !thinking;
        return (
          <li key={station.id} className="animate-rise grid grid-cols-[1.75rem_1fr] gap-x-3">
            <div aria-hidden className="flex flex-col items-center">
              <span className="grid h-7 place-items-center">
                <StationMarker line={line} live={live} tone={markerTone(station)} />
              </span>
              {!last && (
                // The stem grows down to the next station when that station arrives; the negative margins tuck
                // it under this roundel and into the next slot so the line reads as one.
                <span
                  className={cn("animate-stem w-rail -my-1 flex-1 origin-top rounded-sm", lineBg[line])}
                />
              )}
            </div>
            <div className={cn("min-w-0", !last && "pb-4")}>
              <StationBody
                station={station}
                live={live}
                onDecide={onDecide}
                deciding={deciding}
                clampLive={clampLive}
              />
            </div>
          </li>
        );
      })}
      {thinking && <ThinkingStop />}
    </ol>
  );
}
