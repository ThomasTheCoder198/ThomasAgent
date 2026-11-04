"use client";

import { useTranslations } from "next-intl";
import { ChevronDown, TriangleAlert } from "lucide-react";
import { Fragment, useId, useMemo, useState } from "react";

import type { Line } from "@/components/lines";
import { Button } from "@/components/ui/Button";
import { cn } from "@/lib/cn";
import type { RunSummary } from "@/lib/core/types";

import type { ChatMessage } from "../contract";
import { isSourceUnavailable } from "../status";
import {
  isAwaitingApproval,
  isThinking,
  settledSegments,
  toRunView,
  travelled,
  type RunView,
  type Segment,
  type Station,
} from "../run-view";
import { Answer } from "./Answer";
import type { ApprovalDecision } from "./ApprovalSign";
import { MessageFoot } from "./MessageFoot";
import { OrbNote } from "./OrbNote";
import { RegeneratedAnswer } from "./RegeneratedAnswer";
import { RunLine } from "./RunLine";
import { SummaryRow } from "./SummaryRow";

type Props = {
  message: ChatMessage;
  streaming: boolean;
  selectedCitation?: number;
  onCite: (n: number, block?: number) => void;
  onDecide: (decision: ApprovalDecision) => void;
  onInspect?: () => void;
  /** Present only on the newest finished answer. */
  onRegenerate?: () => void;
  /** How the run behind this message ended, when this tab knows: an answered approval of an ended run reads as interrupted. */
  lastRunStatus?: RunSummary["status"];
  historical?: boolean;
};

/** Before the first part arrives, whether the request is queued or the stream is open but silent. */
export function PendingReply() {
  const t = useTranslations("chat");
  return (
    <OrbNote state="solving" size={32} live className="mb-8">
      {t("thinkingLive")}
    </OrbNote>
  );
}

/** While streaming, the newest station is live unless the answer text has taken over or the thinking row is. */
function liveStationId(segments: Segment[], streaming: boolean, thinking: boolean): string | undefined {
  const last = segments.at(-1);
  if (!streaming || thinking || last?.kind !== "steps") return undefined;
  return last.stations.at(-1)?.id;
}

function plainText(segments: Segment[]) {
  return segments.flatMap((s) => (s.kind === "text" ? [s.text] : [])).join("\n\n");
}

function CompactionNote({ turns }: { turns: number }) {
  const t = useTranslations("chat");
  return <p className="text-muted-foreground mb-3 text-[0.8125rem]">{t("compacted", { count: turns })}</p>;
}

/** O4: flags only mark; the count says how many claims to double-check, and the text stays whole. */
function FlagSummary({ count }: { count: number }) {
  const t = useTranslations("chat");
  if (count === 0) return null;
  return (
    <p className="text-muted-foreground mt-2 flex items-center gap-2 text-[0.8125rem]">
      <TriangleAlert aria-hidden className="text-warning size-3.5" />
      {t("flaggedSummary", { count })}
    </p>
  );
}

type StepsProps = {
  segment: Extract<Segment, { kind: "steps" }>;
  /** True for the opening stations of a finished answer, which fold into the summary row. */
  fold: boolean;
  /** The run's stations that actually ran, for the summary row. */
  travelled: Station[];
  pendingLine: Line | undefined;
  liveId: string | undefined;
  /** Draw the thinking row after the last station: the model is working and nothing else is live. */
  thinking: boolean;
  streaming: boolean;
  /** The run is streaming: show only this segment's newest step behind a "Details" toggle. */
  collapseLive: boolean;
  onDecide: (decision: ApprovalDecision) => void;
};

/** One step has nothing to unfold, so the toggle starts at two. */
const MIN_FOLDABLE_STEPS = 2;

/** While a run streams, only its newest step shows; the full trail opens behind this toggle. */
function LiveSteps({
  segment,
  liveId,
  thinking,
  onDecide,
}: Pick<StepsProps, "segment" | "liveId" | "thinking" | "onDecide">) {
  const t = useTranslations("chat");
  const [expanded, setExpanded] = useState(false);
  const trailId = useId();
  const count = segment.stations.length;
  // A pending approval must stay in view, so the run line is never folded while a tool waits for the owner.
  const paused = isAwaitingApproval(segment.stations);
  if (count < MIN_FOLDABLE_STEPS || paused) {
    return (
      <RunLine stations={segment.stations} liveId={liveId} thinking={thinking} onDecide={onDecide} deciding />
    );
  }
  const newest = thinking ? [] : segment.stations.slice(-1);
  return (
    <div>
      <div id={trailId}>
        {expanded ? (
          <RunLine
            stations={segment.stations}
            liveId={liveId}
            thinking={thinking}
            onDecide={onDecide}
            deciding
          />
        ) : (
          <RunLine
            // A new newest step remounts the line so it rises in like any new station.
            key={newest.at(-1)?.id ?? "thinking"}
            stations={newest}
            liveId={liveId}
            thinking={thinking}
            clampLive
            onDecide={onDecide}
            deciding
          />
        )}
      </div>
      <Button
        variant="secondary"
        size="sm"
        onClick={() => setExpanded((v) => !v)}
        aria-expanded={expanded}
        aria-controls={trailId}
        className="text-muted-foreground hover:text-foreground mb-4 max-w-full rounded-full text-[0.8125rem] font-medium max-md:min-h-11"
      >
        <span className="truncate">{expanded ? t("hideDetails") : t("details")}</span>
        <span className="tabular text-xs">{t("stepCount", { count })}</span>
        <ChevronDown aria-hidden className={cn("transition-transform", expanded && "rotate-180")} />
      </Button>
    </div>
  );
}

function Steps({
  segment,
  fold,
  travelled: ran,
  pendingLine,
  liveId,
  thinking,
  streaming,
  collapseLive,
  onDecide,
}: StepsProps) {
  const [expanded, setExpanded] = useState(false);
  const stepsId = useId();
  const warnings = segment.stations.filter(
    (station) => station.kind === "status" && isSourceUnavailable(station.key),
  );
  const details = segment.stations.filter((station) => !warnings.includes(station));
  if (!fold && collapseLive) {
    return <LiveSteps segment={segment} liveId={liveId} thinking={thinking} onDecide={onDecide} />;
  }
  if (!fold) {
    return (
      <RunLine
        stations={segment.stations}
        liveId={liveId}
        thinking={thinking}
        onDecide={onDecide}
        deciding={streaming}
      />
    );
  }
  return (
    <div>
      <SummaryRow
        stations={ran}
        pendingLine={pendingLine}
        expanded={expanded}
        onToggle={() => setExpanded((v) => !v)}
        controls={stepsId}
      />
      {/* Unfolds by animating grid rows 0fr → 1fr; `inert` keeps folded stations out of tab order. */}
      <div
        id={stepsId}
        inert={!expanded}
        className={cn(
          "ease-out-expo grid transition-[grid-template-rows,opacity] duration-300",
          expanded ? "grid-rows-[1fr] opacity-100" : "grid-rows-[0fr] opacity-0",
        )}
      >
        <div className="min-h-0 overflow-hidden">
          <RunLine stations={details} onDecide={onDecide} />
        </div>
      </div>
      {warnings.length > 0 && (
        <div role="status" aria-live="polite">
          <RunLine stations={warnings} onDecide={onDecide} />
        </div>
      )}
    </div>
  );
}

/** What the render needs to know about the message's shape, decided once per update. */
function shapeOf(view: RunView, segments: Segment[], streaming: boolean) {
  const hasText = segments.some((s) => s.kind === "text");
  const pending = view.stations.find((s) => s.kind === "tool" && s.state === "awaiting");
  const thinking = isThinking(segments, streaming);
  return {
    liveId: liveStationId(segments, streaming, thinking),
    // While a run streams every steps segment (also the ones the answer text has moved past) folds to its newest step.
    collapseSteps: streaming,
    thinking,
    hasText,
    // Once the answer exists the opening stations fold into the summary row; later tool stations stay in place.
    foldFirst: hasText && !streaming,
    paused: isAwaitingApproval(view.stations),
    pendingLine: pending?.kind === "tool" ? pending.line : undefined,
    lastTextId: segments.findLast((s) => s.kind === "text")?.id,
  };
}

export function AssistantMessage({
  message,
  streaming,
  selectedCitation,
  onCite,
  onDecide,
  onInspect,
  onRegenerate,
  lastRunStatus,
  historical,
}: Props) {
  const view = useMemo(
    () => toRunView(message, { lastRunStatus, historical }),
    [message, lastRunStatus, historical],
  );
  const flagged = useMemo(() => new Set(view.flags.keys()), [view]);
  const citationNumbers = useMemo(() => view.citations.map((c) => c.n), [view]);
  const segments = settledSegments(view.segments, streaming);
  const shape = shapeOf(view, segments, streaming);
  if (segments.length === 0 && streaming) return <PendingReply />;

  return (
    <article className="animate-rise mb-8" aria-busy={streaming}>
      {view.compaction && <CompactionNote turns={view.compaction.summarizedTurns} />}
      {segments.map((segment, index) =>
        segment.kind === "text" ? (
          <Fragment key={segment.id}>
            <Answer
              text={segment.text}
              streaming={segment.streaming && streaming}
              citationNumbers={citationNumbers}
              flagged={flagged}
              selected={selectedCitation}
              onCite={onCite}
            />
            {segment.id === shape.lastTextId && !streaming && <FlagSummary count={view.flags.size} />}
            {segment.id === shape.lastTextId && !streaming && view.regenerated && (
              <RegeneratedAnswer
                text={view.regenerated.text}
                citationNumbers={citationNumbers}
                selected={selectedCitation}
                onCite={onCite}
              />
            )}
          </Fragment>
        ) : (
          <Steps
            key={segment.id}
            segment={segment}
            fold={index === 0 && shape.foldFirst}
            travelled={travelled(view.stations)}
            pendingLine={shape.pendingLine}
            liveId={shape.liveId}
            thinking={shape.thinking && index === segments.length - 1}
            streaming={streaming}
            collapseLive={shape.collapseSteps}
            onDecide={onDecide}
          />
        ),
      )}
      {streaming && segments.at(-1)?.kind === "text" && <WritingNote />}
      {!streaming && shape.hasText && !shape.paused && (
        <MessageFoot
          text={plainText(segments)}
          usage={view.usage}
          onInspect={onInspect}
          onRegenerate={onRegenerate}
        />
      )}
    </article>
  );
}

function WritingNote() {
  const t = useTranslations("chat");
  return (
    <OrbNote state="composing" size={20} className="mt-2 text-[0.8125rem]">
      {t("writingLive")}
    </OrbNote>
  );
}

export function UserMessage({ message }: { message: ChatMessage }) {
  const text = message.parts.flatMap((p) => (p.type === "text" ? [p.text] : [])).join("\n");
  return (
    <div className="animate-rise mb-8 flex justify-end">
      <p className="border-border bg-card max-w-[80%] rounded-lg rounded-br-sm border px-4 py-3 text-[0.9375rem] break-words whitespace-pre-wrap">
        {text}
      </p>
    </div>
  );
}
