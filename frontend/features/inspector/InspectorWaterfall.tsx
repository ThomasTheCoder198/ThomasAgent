"use client";

import { Check, Copy, RefreshCw } from "lucide-react";
import { useLocale, useTranslations } from "next-intl";
import { useId, useState, type ReactNode } from "react";

import { lineBg, lineBorder } from "@/components/lines";
import { Badge } from "@/components/ui/Badge";
import { Button } from "@/components/ui/Button";
import type { Station } from "@/features/chat/run-view";
import { NO_FIGURE } from "@/features/usage/cost-label";
import type { Locale } from "@/i18n/config";
import { cn } from "@/lib/cn";
import type { InspectedRun, InspectedStep, RunInspection } from "@/lib/core/types";
import { formatSeconds, formatTokens } from "@/lib/format";
import { useNotify } from "@/lib/useNotify";

import { CostText } from "./CostText";
import { EvalCandidateButton } from "./EvalCandidateButton";
import { StepDetail } from "./StepDetail";
import {
  barOf,
  errorMessageOf,
  kindLabelKey,
  lineOfStep,
  offsetMs,
  runCostOf,
  routeLabelKey,
  routerDetailOf,
  stationOf,
  stepCostOf,
  timelineOf,
  type Timeline,
} from "./step-view";

type Props = {
  inspection: RunInspection;
  /** The thread's tool parts: a tool step reads its query and chunks from the part with the same `toolCallId`. */
  stations: readonly Station[];
  /** Asks core again; shown for a run that may still change. */
  onReload?: () => void;
  /** Core reported an open run; the bounded refreshes continue in the background. */
  updating?: boolean;
  /** The org the run belongs to; without it the "add to eval dataset" button is not offered. */
  orgId?: string;
  /** Opens another run of an approval chain; without it the chain is named but not linked. */
  onOpenRun?: (runId: string) => void;
};

const COPIED_RESET_MS = 1600;
/** A run id is a uuid; the first block is enough to tell the runs of one chain apart, and the title keeps the whole. */
const SHORT_RUN_ID_LENGTH = 8;
const MIDDLE = 0.5;
const STATUS_VARIANT = {
  running: "default",
  completed: "success",
  failed: "destructive",
  cancelled: "warning",
  awaiting_approval: "warning",
  resumed: "default",
} as const satisfies Record<InspectedRun["status"], "default" | "success" | "destructive" | "warning">;

function useSeconds() {
  const chat = useTranslations("chat");
  const locale = useLocale();
  return (ms: number) => chat("seconds", { seconds: formatSeconds(ms, locale) });
}

function RequestId({ id }: { id: string }) {
  const t = useTranslations("inspector");
  const common = useTranslations("common");
  const notify = useNotify();
  const [copied, setCopied] = useState(false);
  async function copy() {
    try {
      await navigator.clipboard.writeText(id);
    } catch (err) {
      notify.error(err);
      return;
    }
    setCopied(true);
    setTimeout(() => setCopied(false), COPIED_RESET_MS);
  }
  const label = copied ? t("requestIdCopied") : t("copyRequestId");
  return (
    <div className="flex items-center gap-1">
      <span className="text-muted-foreground shrink-0 text-xs">{common("requestIdLabel")}</span>
      <span className="tabular min-w-0 flex-1 truncate text-xs" title={id}>
        {id}
      </span>
      <Button variant="ghost" size="icon-sm" aria-label={label} title={label} onClick={copy}>
        {copied ? <Check aria-hidden /> : <Copy aria-hidden />}
      </Button>
    </div>
  );
}

/** Core omits every amount for a member without usage.read (D12): no key means no figure, not a "–". */
function RunCostFigure({ inspection, label }: { inspection: RunInspection; label: string }) {
  if (inspection.run.costUsd === undefined) return null;
  return (
    <Figure label={label}>
      <CostText cost={runCostOf(inspection)} />
    </Figure>
  );
}

function StepCost({ step }: { step: InspectedStep }) {
  if (step.costUsd === undefined) return null;
  return (
    <span className="tabular text-muted-foreground max-w-[7.5rem] truncate text-right text-xs">
      <CostText cost={stepCostOf(step)} />
    </span>
  );
}

function Figure({ label, children }: { label: string; children: ReactNode }) {
  return (
    <div>
      <dt className="text-muted-foreground text-xs">{label}</dt>
      <dd className="tabular text-sm">{children}</dd>
    </div>
  );
}

/**
 * An approval parks a run and a continuation run carries on (index R1); the two are one piece of work, so each names
 * the other and opens it.
 */
function ChainLink({
  messageKey,
  runId,
  onOpenRun,
}: {
  messageKey: "chainFrom" | "chainBy";
  runId: string;
  onOpenRun: Props["onOpenRun"];
}) {
  const t = useTranslations("inspector");
  const label = t(messageKey, { id: runId.slice(0, SHORT_RUN_ID_LENGTH) });
  if (!onOpenRun)
    return (
      <p className="tabular text-muted-foreground text-xs" title={runId}>
        {label}
      </p>
    );
  return (
    <Button
      variant="link"
      size="sm"
      title={runId}
      onClick={() => onOpenRun(runId)}
      className="tabular h-auto self-start p-0 text-xs max-md:min-h-11"
    >
      {label}
    </Button>
  );
}

function ChainLinks({ run, onOpenRun }: { run: InspectedRun; onOpenRun: Props["onOpenRun"] }) {
  return (
    <>
      {run.resumedFromRunId && (
        <ChainLink messageKey="chainFrom" runId={run.resumedFromRunId} onOpenRun={onOpenRun} />
      )}
      {run.resumedByRunId && (
        <ChainLink messageKey="chainBy" runId={run.resumedByRunId} onOpenRun={onOpenRun} />
      )}
    </>
  );
}

/** The run in one glance: how it ended, how long it took, what it cost and where to quote it from. */
function RunSummary({
  inspection,
  onReload,
  orgId,
  onOpenRun,
}: Pick<Props, "inspection" | "onReload" | "orgId" | "onOpenRun">) {
  const t = useTranslations("inspector");
  const evidence = useTranslations("evidence");
  const usage = useTranslations("usage");
  const locale = useLocale() as Locale;
  const seconds = useSeconds();
  const { run, unpricedCalls } = inspection;
  const duration = run.finishedAt ? Date.parse(run.finishedAt) - Date.parse(run.startedAt) : undefined;
  return (
    <div className="border-divider flex flex-col gap-3 border-b pb-4">
      <div className="flex items-center gap-2">
        <Badge variant={STATUS_VARIANT[run.status]}>{t(`status.${run.status}`)}</Badge>
        <span className="tabular text-muted-foreground min-w-0 flex-1 truncate text-xs" title={run.modelRef}>
          {run.modelRef}
        </span>
        {onReload && (
          <Button
            variant="ghost"
            size="icon-sm"
            aria-label={t("reload")}
            title={t("reload")}
            onClick={onReload}
          >
            <RefreshCw aria-hidden />
          </Button>
        )}
      </div>
      <dl className="flex flex-wrap gap-x-6 gap-y-2">
        <Figure label={evidence("duration")}>{duration === undefined ? NO_FIGURE : seconds(duration)}</Figure>
        <RunCostFigure inspection={inspection} label={evidence("cost")} />
        <Figure label={usage("tokensLabel")}>
          {usage("tokensValue", {
            input: formatTokens(run.inputTokens, locale),
            output: formatTokens(run.outputTokens, locale),
          })}
        </Figure>
      </dl>
      {unpricedCalls > 0 && (
        <p className="text-muted-foreground text-xs">{t("unpricedNote", { count: unpricedCalls })}</p>
      )}
      {run.errorCode && (
        <p className="text-destructive text-xs">
          {errorMessageOf(run.errorCode, locale)} <span className="tabular">({run.errorCode})</span>
        </p>
      )}
      <ChainLinks run={run} onOpenRun={onOpenRun} />
      {run.requestId && <RequestId id={run.requestId} />}
      {orgId && run.status === "completed" && <EvalCandidateButton orgId={orgId} runId={run.id} />}
    </div>
  );
}

/** Zero, the middle and the end of the run: enough to read a bar's place, quiet enough to stay out of the way. */
function Axis({ timeline }: { timeline: Timeline }) {
  const seconds = useSeconds();
  return (
    <div aria-hidden className="tabular text-muted-foreground flex justify-between px-2 text-xs">
      <span>{seconds(0)}</span>
      <span>{seconds(timeline.spanMs * MIDDLE)}</span>
      <span>{seconds(timeline.spanMs)}</span>
    </div>
  );
}

type RowProps = {
  step: InspectedStep;
  timeline: Timeline;
  station: ReturnType<typeof stationOf>;
  open: boolean;
  onToggle: () => void;
};

function StepRow({ step, timeline, station, open, onToggle }: RowProps) {
  const t = useTranslations("inspector");
  const seconds = useSeconds();
  const detailId = useId();
  const line = lineOfStep(step, station);
  const bar = barOf(step, timeline);
  const name =
    step.kind === "router" ? t(routeLabelKey(routerDetailOf(step.detail).route ?? step.name)) : step.name;
  return (
    <li>
      <button
        type="button"
        aria-expanded={open}
        aria-controls={detailId}
        onClick={onToggle}
        className="hover:bg-accent/40 aria-expanded:bg-accent/40 focus-visible:ring-ring w-full rounded-sm px-2 py-2 text-left outline-none focus-visible:ring-2 max-md:min-h-11"
      >
        <span className="flex items-baseline gap-2">
          <span className="min-w-0 flex-1 truncate py-0.5 text-sm" title={name}>
            <span className="font-medium">{t(`kind.${kindLabelKey(step)}`)}</span>
            {name && <span className="text-muted-foreground tabular"> · {name}</span>}
          </span>
          {step.outcome !== "success" && (
            <span
              className={cn(
                "text-xs",
                step.outcome === "error" ? "text-destructive" : "text-muted-foreground",
              )}
            >
              {t(`outcome.${step.outcome}`)}
            </span>
          )}
          <span className="tabular text-xs">{seconds(step.durationMs)}</span>
          <StepCost step={step} />
        </span>
        {step.durationMs === 0 && <span className="sr-only">{t("zeroDuration")}</span>}
        <span aria-hidden className="bg-secondary relative mt-1.5 block h-2 rounded-sm">
          <span
            data-slot="step-bar"
            data-step={step.step}
            className={cn(
              "absolute inset-y-0 rounded-sm",
              lineBg[line],
              step.outcome === "skipped" && "opacity-40",
            )}
            style={{ left: `${bar.left}%`, width: `${bar.width}%` }}
          />
          {step.durationMs === 0 && (
            <span
              data-slot="step-zero-tick"
              className={cn("absolute inset-y-0 w-px", lineBg[line])}
              style={{ left: `${bar.left}%` }}
            />
          )}
        </span>
      </button>
      {open && (
        // pr-2 matches the row button's px-2, so a number in the detail ends under the cost column.
        <div id={detailId} className={cn("mt-1 mb-2 ml-2 border-l-2 py-1 pr-2 pl-3", lineBorder[line])}>
          <StepDetail step={step} station={station} offsetMs={offsetMs(step, timeline)} />
        </div>
      )}
    </li>
  );
}

/**
 * The run as a waterfall (M4.2): one bar per step on the run's own time scale, so the long step shows itself. Bars
 * are hairline-thin marks in the tool's line colour (model work in ink); the numbers sit in the row, so the bar
 * itself carries no information the text lacks. A step opens in place, because the panel is too narrow for a
 * second column.
 */
export function InspectorWaterfall({
  inspection,
  stations,
  onReload,
  updating = false,
  orgId,
  onOpenRun,
}: Props) {
  const t = useTranslations("inspector");
  const [openStep, setOpenStep] = useState<number | undefined>(undefined);
  const timeline = timelineOf(inspection);
  return (
    <div className="p-4">
      {updating && (
        <p role="status" aria-live="polite" className="text-muted-foreground mb-3 text-sm">
          {t("updating")}
        </p>
      )}
      <RunSummary inspection={inspection} onReload={onReload} orgId={orgId} onOpenRun={onOpenRun} />
      {inspection.steps.length === 0 ? (
        <p className="text-muted-foreground pt-4 text-sm">{t("empty")}</p>
      ) : (
        <div className="flex flex-col gap-1 pt-4">
          <Axis timeline={timeline} />
          <ol aria-label={t("stepsLabel")} className="flex flex-col">
            {inspection.steps.map((step) => (
              <StepRow
                key={step.step}
                step={step}
                timeline={timeline}
                station={stationOf(step, stations)}
                open={openStep === step.step}
                onToggle={() => setOpenStep((current) => (current === step.step ? undefined : step.step))}
              />
            ))}
          </ol>
        </div>
      )}
    </div>
  );
}
