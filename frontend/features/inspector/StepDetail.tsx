"use client";

import { ExternalLink } from "lucide-react";
import { useLocale, useTranslations } from "next-intl";

import { Button } from "@/components/ui/Button";
import type { ToolStation } from "@/features/chat/run-view";
import type { Locale } from "@/i18n/config";
import type { InspectedStep } from "@/lib/core/types";
import { formatPercent, formatScore, formatSeconds, formatTokens } from "@/lib/format";

import {
  chunksOf,
  citationCheckOf,
  compactionOf,
  errorMessageOf,
  followUpStandaloneOf,
  modelDetailOf,
  queryOf,
  rewriteKindOf,
  routerDetailOf,
  routeLabelKey,
} from "./step-view";

type Props = {
  step: InspectedStep;
  /** The tool part the step joins by `toolCallId`; undefined for steps with no part, or before the thread loaded. */
  station: ToolStation | undefined;
  /** Seconds from the run's start to this step, shown with the other facts. */
  offsetMs?: number;
};

type T = ReturnType<typeof useTranslations<"inspector">>;

function RouterFacts({ step }: { step: InspectedStep }) {
  const t = useTranslations("inspector");
  const locale = useLocale();
  const { route, confidence, calibrated } = routerDetailOf(step.detail);
  return (
    <div className="flex flex-col gap-1">
      {route && <p>{t("routerRoute", { route: t(routeLabelKey(route)) })}</p>}
      {confidence !== undefined && (
        <p className="tabular text-muted-foreground text-xs">
          {t("routerConfidence", { percent: formatPercent(confidence, locale) })}
          {" · "}
          {calibrated ? t("calibrated") : t("uncalibrated")}
        </p>
      )}
    </div>
  );
}

function ModelFacts({ step }: { step: InspectedStep }) {
  const t = useTranslations("inspector");
  const locale = useLocale();
  const { prompt, toolsOffered } = modelDetailOf(step.detail);
  return (
    <div className="text-muted-foreground flex flex-col gap-1 text-xs">
      {prompt && (
        <p className="tabular">
          {t("promptSizes", {
            system: formatTokens(prompt.system, locale),
            history: formatTokens(prompt.history, locale),
            summary: formatTokens(prompt.summary, locale),
          })}
        </p>
      )}
      {toolsOffered.length > 0 && (
        <p className="tabular break-words">{t("toolsOffered", { tools: toolsOffered.join(", ") })}</p>
      )}
    </div>
  );
}

function Chunks({ station }: { station: ToolStation }) {
  const t = useTranslations("inspector");
  const locale = useLocale();
  const found = chunksOf(station);
  if (!found) return null;
  if (found.chunks.length === 0) return <p className="text-muted-foreground text-xs">{t("noChunks")}</p>;
  return (
    <div>
      <p className="text-muted-foreground mb-1 text-xs font-medium">{t("chunks")}</p>
      <ol className="flex flex-col gap-1.5">
        {found.chunks.map((chunk) => (
          <li key={chunk.key} className="flex items-baseline gap-2 text-xs">
            <span className="min-w-0 flex-1 break-words">
              <span className="tabular">{chunk.fileName}</span>
              {chunk.section.length > 0 && (
                <span className="text-muted-foreground"> · {chunk.section.join(" › ")}</span>
              )}
              {chunk.page !== null && (
                <span className="text-muted-foreground tabular"> · p.{chunk.page}</span>
              )}
            </span>
            <span className="tabular text-muted-foreground shrink-0" title={t("chunkScore")}>
              {formatScore(chunk.score, locale)}
            </span>
          </li>
        ))}
      </ol>
    </div>
  );
}

/** D5: what the model asked for and which chunks came back; the full candidate list is in the Phoenix trace. */
function ToolFacts({ step, station }: { step: InspectedStep; station: ToolStation | undefined }) {
  const t = useTranslations("inspector");
  const query = queryOf(station);
  return (
    <div className="flex flex-col gap-3">
      {query && (
        <div>
          <p className="text-muted-foreground mb-1 text-xs font-medium">{t("querySent")}</p>
          <p className="tabular text-sm break-words">{query}</p>
        </div>
      )}
      {step.kind === "rewrite" && step.outcome === "success" && (
        <p className="text-muted-foreground text-xs">{t("rewriteRetried")}</p>
      )}
      {step.kind === "rewrite" && step.outcome !== "success" && (
        <p className="text-muted-foreground text-xs">{t("rewriteSkipped")}</p>
      )}
      {step.kind === "tool" && station && <Chunks station={station} />}
    </div>
  );
}

/** The follow-up rewrite keeps no text in core (M4 R7), so it states only whether chat.fast restated the question. */
function FollowUpFacts({ step }: { step: InspectedStep }) {
  const t = useTranslations("inspector");
  const standalone = followUpStandaloneOf(step.detail);
  return (
    <p className="text-muted-foreground text-xs">
      {t(standalone ? "followUpStandalone" : "followUpRewritten")}
    </p>
  );
}

/** The corrective rewrite (and one from before `detail.kind`) is a retried search; the follow-up one has its own facts. */
function RewriteFacts({ step, station }: Pick<Props, "step" | "station">) {
  if (rewriteKindOf(step.detail) === "followup") return <FollowUpFacts step={step} />;
  return <ToolFacts step={step} station={station} />;
}

function KindFacts({ step, station }: Pick<Props, "step" | "station">) {
  const t = useTranslations("inspector");
  if (step.kind === "router") return <RouterFacts step={step} />;
  if (step.kind === "model") return <ModelFacts step={step} />;
  if (step.kind === "rewrite") return <RewriteFacts step={step} station={station} />;
  if (step.kind === "tool") return <ToolFacts step={step} station={station} />;
  if (step.kind === "citation_check") {
    const check = citationCheckOf(step.detail);
    return check && <p className="tabular text-xs">{t("citationCheck", check)}</p>;
  }
  if (step.kind === "compaction") {
    const turns = compactionOf(step.detail);
    return turns !== undefined && <p className="tabular text-xs">{t("compaction", { count: turns })}</p>;
  }
  return null;
}

/** Tokens, calls and retries of the step, in one quiet mono line; nothing is shown for a part of it that is zero. */
function usageLine(step: InspectedStep, offsetMs: number | undefined, t: T, locale: string, seconds: string) {
  const parts: string[] = [];
  if (offsetMs !== undefined) parts.push(t("startsAt", { seconds }));
  if (step.inputTokens + step.outputTokens > 0)
    parts.push(
      t("tokensValue", {
        input: formatTokens(step.inputTokens, locale),
        output: formatTokens(step.outputTokens, locale),
      }),
    );
  if (step.calls > 0) parts.push(t("calls", { count: step.calls }));
  if (step.attempts > step.calls) parts.push(t("attempts", { count: step.attempts }));
  return parts.join(" · ");
}

/**
 * One step opened: its facts, what the step did (by kind), the error if it failed, and the Phoenix link. The link
 * is core's `traceUrl` as given (R8); this view never builds one.
 */
export function StepDetail({ step, station, offsetMs }: Props) {
  const t = useTranslations("inspector");
  const chat = useTranslations("chat");
  const locale = useLocale() as Locale;
  const seconds = chat("seconds", { seconds: formatSeconds(offsetMs ?? 0, locale) });
  const usage = usageLine(step, offsetMs, t, locale, seconds);
  return (
    <div className="flex flex-col gap-3 text-sm">
      {usage && <p className="tabular text-muted-foreground text-xs">{usage}</p>}
      <KindFacts step={step} station={station} />
      {step.errorCode && (
        <p className="text-destructive text-xs">
          {errorMessageOf(step.errorCode, locale)} <span className="tabular">({step.errorCode})</span>
        </p>
      )}
      {step.traceUrl && (
        <Button asChild variant="outline" size="sm" className="self-start">
          <a href={step.traceUrl} target="_blank" rel="noreferrer">
            <ExternalLink aria-hidden />
            {t("openTrace")}
          </a>
        </Button>
      )}
    </div>
  );
}
