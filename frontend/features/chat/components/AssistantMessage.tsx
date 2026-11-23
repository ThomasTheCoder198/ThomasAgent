"use client";

import { useTranslations } from "next-intl";
import { ChevronDown, TriangleAlert } from "lucide-react";
import { Fragment, useId, useMemo, useState } from "react";

import type { Line } from "@/components/lines";
import { Button } from "@/components/ui/Button";
import { MessageAttachments, sentFiles } from "@/features/attachments/components/MessageAttachments";
import type { ConversationAttachments } from "@/features/attachments/useConversationAttachments";
import { cn } from "@/lib/cn";
import type { RunSummary } from "@/lib/core/types";

import type { ChatMessage } from "../contract";
import { isSourceUnavailable } from "../status";
import {
  isAwaitingApproval,
  isThinking,
  settledSegments,
  splitTurn,
  toRunView,
  travelled,
  type RunView,
  type Segment,
  type Station,
  type WorkStep,
} from "../run-view";
import { Answer } from "./Answer";
import type { ApprovalDecision } from "./ApprovalSign";
import { MessageFoot } from "./MessageFoot";
import { NarrationEvidenceContext } from "./NarrationNote";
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
  return <p className="text-muted-foreground text-caption mb-3">{t("compacted", { count: turns })}</p>;
}

/** O4: flags only mark; the count says how many claims to double-check, and the text stays whole. */
function FlagSummary({ count }: { count: number }) {
  const t = useTranslations("chat");
  if (count === 0) return null;
  return (
    <p className="text-muted-foreground text-caption mt-2 flex items-center gap-2">
      <TriangleAlert aria-hidden className="text-warning size-3.5" />
      {t("flaggedSummary", { count })}
    </p>
  );
}

type StepsProps = {
  /** Every step of the run, text between rounds included: one trail however the model's text split the stations. */
  steps: WorkStep[];
  /** True once the answer exists: the whole trail folds into the summary row. */
  fold: boolean;
  /** The run's stations that actually ran, for the summary row. */
  travelled: Station[];
  pendingLine: Line | undefined;
  liveId: string | undefined;
  /** Draw the thinking row after the last station: the model is working and nothing else is live. */
  thinking: boolean;
  streaming: boolean;
  /** The run is streaming: show only the newest step behind a "Details" toggle. */
  collapseLive: boolean;
  onDecide: (decision: ApprovalDecision) => void;
};

/** One step has nothing to unfold, so the toggle starts at two. */
const MIN_FOLDABLE_STEPS = 2;

/** While a run streams, only its newest step shows; the full trail opens behind this toggle. */
function LiveSteps({
  steps,
  liveId,
  thinking,
  onDecide,
}: Pick<StepsProps, "steps" | "liveId" | "thinking" | "onDecide">) {
  const t = useTranslations("chat");
  const [expanded, setExpanded] = useState(false);
  const trailId = useId();
  const count = steps.length;
  // A pending approval must stay in view, so the run line is never folded while a tool waits for the owner.
  const paused = isAwaitingApproval(steps);
  if (count < MIN_FOLDABLE_STEPS || paused) {
    return <RunLine stations={steps} liveId={liveId} thinking={thinking} onDecide={onDecide} deciding />;
  }
  const newest = thinking ? [] : steps.slice(-1);
  return (
    <div>
      <div id={trailId}>
        {expanded ? (
          <RunLine stations={steps} liveId={liveId} thinking={thinking} onDecide={onDecide} deciding />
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
        className="text-muted-foreground hover:text-foreground text-caption mb-4 max-w-full rounded-full font-medium max-md:min-h-11"
      >
        <span className="truncate">{expanded ? t("hideDetails") : t("details")}</span>
        <span className="tabular text-xs">{t("stepCount", { count })}</span>
        <ChevronDown aria-hidden className={cn("transition-transform", expanded && "rotate-180")} />
      </Button>
    </div>
  );
}

function Steps({
  steps,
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
  const warnings = steps.filter((station) => station.kind === "status" && isSourceUnavailable(station.key));
  const details = steps.filter((station) => !warnings.includes(station));
  if (!fold && collapseLive) {
    return <LiveSteps steps={steps} liveId={liveId} thinking={thinking} onDecide={onDecide} />;
  }
  if (!fold) {
    return (
      <RunLine
        stations={steps}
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
function shapeOf(view: RunView, segments: Segment[], answer: { id: string }[], streaming: boolean) {
  const hasText = answer.length > 0;
  const pending = view.stations.find((s) => s.kind === "tool" && s.state === "awaiting");
  const thinking = isThinking(segments, streaming);
  return {
    liveId: liveStationId(segments, streaming, thinking),
    // While a run streams every steps segment (also the ones the answer text has moved past) folds to its newest step.
    collapseSteps: streaming,
    thinking,
    hasText,
    writing: streaming && segments.at(-1)?.kind === "text",
    showFoot: hasText && !streaming && !isAwaitingApproval(view.stations),
    // Once the answer exists the whole trail folds into the one summary row, unless a sign waits for the owner inside it.
    foldWork: hasText && !streaming && !isAwaitingApproval(view.stations),
    pendingLine: pending?.kind === "tool" ? pending.line : undefined,
    lastTextId: answer.at(-1)?.id,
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
  const segments = settledSegments(view.segments, streaming);
  const known = useMemo(() => new Set(view.citations.map((c) => c.n)), [view.citations]);
  const { work, answer } = splitTurn(segments, known);
  const evidence = useMemo(
    () => ({ citations: view.citations, flagged, selected: selectedCitation, onCite }),
    [view.citations, flagged, selectedCitation, onCite],
  );
  const shape = shapeOf(view, segments, answer, streaming);
  if (segments.length === 0 && streaming) return <PendingReply />;

  return (
    <article className="animate-rise mb-8" aria-busy={streaming}>
      {view.compaction && <CompactionNote turns={view.compaction.summarizedTurns} />}
      {work.length > 0 && (
        <NarrationEvidenceContext.Provider value={evidence}>
          <Steps
            steps={work}
            fold={shape.foldWork}
            travelled={travelled(view.stations)}
            pendingLine={shape.pendingLine}
            liveId={shape.liveId}
            thinking={shape.thinking}
            streaming={streaming}
            collapseLive={shape.collapseSteps}
            onDecide={onDecide}
          />
        </NarrationEvidenceContext.Provider>
      )}
      {answer.map((segment) => (
        <Fragment key={segment.id}>
          <Answer
            text={segment.text}
            streaming={segment.streaming && streaming}
            citations={view.citations}
            flagged={flagged}
            selected={selectedCitation}
            onCite={onCite}
          />
          {segment.id === shape.lastTextId && !streaming && <FlagSummary count={view.flags.size} />}
          {segment.id === shape.lastTextId && !streaming && view.regenerated && (
            <RegeneratedAnswer
              text={view.regenerated.text}
              citations={view.citations}
              selected={selectedCitation}
              onCite={onCite}
            />
          )}
        </Fragment>
      ))}
      {shape.writing && <WritingNote />}
      {shape.showFoot && (
        <MessageFoot
          text={plainText(answer)}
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
    <OrbNote state="composing" size={20} className="text-caption mt-2">
      {t("writingLive")}
    </OrbNote>
  );
}

/** The user's turn: its files as chips (status from the conversation's attachment list), then the text bubble. */
export function UserMessage({
  message,
  attachments,
}: {
  message: ChatMessage;
  attachments?: ConversationAttachments;
}) {
  const text = message.parts.flatMap((p) => (p.type === "text" ? [p.text] : [])).join("\n");
  const files = sentFiles(message.parts);
  return (
    <div className="animate-rise mb-8 flex flex-col items-end">
      {attachments && <MessageAttachments files={files} attachments={attachments} />}
      {text && (
        <p className="border-border bg-card text-body max-w-[80%] rounded-lg rounded-br-sm border px-4 py-3 break-words whitespace-pre-wrap">
          {text}
        </p>
      )}
    </div>
  );
}
