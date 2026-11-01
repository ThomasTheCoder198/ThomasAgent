"use client";

import { useLocale, useTranslations } from "next-intl";
import { createElement, useEffect, useRef, useState } from "react";

import type { Locale } from "@/i18n/config";
import { ApiError } from "@/lib/api/client";
import { ErrorCode, errorDefinitions } from "@/lib/errors/codes.gen";
import { notifyProblem } from "@/lib/notify";

import { steerRun, stopRun, type StopAnswer } from "./api";
import { closePendingApprovals, STALE_APPROVAL_CODES, stoppedElsewhere } from "./approvals";
import { APPROVAL_REASON, type ChatMessage } from "./contract";
import { stoppedRunOf } from "./run-notice";
import type { useRunState } from "./useRunRecord";

/** Streaming Stop races the run's own ending; missing/inactive answers need no toast. */
const RUN_GONE: ReadonlySet<string> = new Set([ErrorCode.NOT_FOUND, ErrorCode.RUN_NOT_ACTIVE]);

type Options = {
  orgId: string;
  busy: boolean;
  approvalPending?: boolean;
  setMessages: (messages: ChatMessage[]) => void;
  messages: ChatMessage[];
  /** Ends the stream in the browser. */
  abort: () => Promise<void>;
  /** The id of the latest chat request, quoted when a stopped run is reported. */
  requestId: () => string | undefined;
  run: ReturnType<typeof useRunState>;
  onError: (error: unknown) => void;
};

function addressedRunId({ busy, approvalPending, messages, run }: Options) {
  // Both need the run id from the `start` part; before it arrives there is nothing to address (Review Focus 2).
  // Only the thread's last message can be the streaming run's: until `start` adds it, the latest assistant message
  // belongs to the previous, finished run, and addressing that one answers RUN_NOT_ACTIVE.
  const last = messages.at(-1);
  if (last?.role !== "assistant") return undefined;
  if (busy) return last.metadata?.runId;
  return approvalPending ? (run.lastRun?.id ?? last.metadata?.runId) : undefined;
}

/** Stop for this tab's live or parked run; Steer only while it streams (R17, PW-2c3). */
export function useRunControls(options: Options) {
  const { orgId, busy, onError } = options;
  const locale = useLocale() as Locale;
  const [steering, setSteering] = useState(false);
  const runId = addressedRunId(options);
  const stop = useStopControl(options, runId);
  const canSteer = busy && !!runId && !steering;

  async function steer(text: string) {
    if (!canSteer || !runId) return;
    setSteering(true);
    try {
      await steerRun(orgId, runId, text, locale);
    } catch (err) {
      onError(err);
    } finally {
      setSteering(false);
    }
  }

  return { canSteer, steering, steer, stop };
}

/** A Stop that found its approval already settled elsewhere: read the thread again and say so once. */
function staleStop(run: Options["run"], error: ApiError, notice: (error: ApiError) => void) {
  run.setStreamError(error);
  notice(error);
}

function stopError(
  err: unknown,
  { approvalPending, run, onError }: Options,
  staleNotice: (error: ApiError) => void,
) {
  if (approvalPending && err instanceof ApiError && STALE_APPROVAL_CODES.has(err.code)) {
    run.setStreamError(err);
    if (err.code !== ErrorCode.RUN_NOT_ACTIVE) staleNotice(err);
    return;
  }
  if (approvalPending && err instanceof ApiError && err.code === ErrorCode.NOT_FOUND) {
    // Re-coded for this Stop only: a NOT_FOUND from any other call must keep its own notice instead of being
    // replaced by the stored thread.
    staleStop(
      run,
      new ApiError(ErrorCode.RUN_NOT_ACTIVE, err.message, err.status, err.details, err.requestId),
      staleNotice,
    );
    return;
  }
  if (!(err instanceof ApiError && RUN_GONE.has(err.code))) onError(err);
}

/** The 202 of a Stop that lost the race, in the shape the NOT_FOUND path already handles (catalog text, no raw status). */
function stoppedElsewhereError(locale: Locale, requestId: string | undefined) {
  const spec = errorDefinitions[ErrorCode.RUN_NOT_ACTIVE];
  return new ApiError(ErrorCode.RUN_NOT_ACTIVE, spec.message[locale], spec.httpStatus, undefined, requestId);
}

/** What core's 202 for a Stop changes in the thread: Stopped, or (for a parked run) a sign settled elsewhere. */
function settleStop(
  options: Options,
  runId: string,
  { status, requestId: stopRequestId }: StopAnswer,
  locale: Locale,
  staleNotice: (error: ApiError) => void,
) {
  const { approvalPending, run, requestId, messages, setMessages } = options;
  if (approvalPending && stoppedElsewhere(status)) {
    // Core answers a Stop on a settled run with 202 and its stored status (idempotent), not an error.
    staleStop(run, stoppedElsewhereError(locale, stopRequestId), staleNotice);
    return;
  }
  run.setLastRun(stoppedRunOf(status, runId, requestId()));
  if (approvalPending && status === "cancelled") {
    setMessages(closePendingApprovals(messages, APPROVAL_REASON.stopped));
  }
}

function useStopControl(options: Options, runId: string | undefined) {
  const { orgId, busy, approvalPending, messages, abort } = options;
  const locale = useLocale() as Locale;
  const t = useTranslations("chat");
  const common = useTranslations("common");
  const revision = useRef(0);
  useEffect(() => {
    revision.current += 1;
    return () => {
      revision.current += 1;
    };
  }, [busy, messages]);
  const staleNotice = (failure: ApiError) =>
    notifyProblem(
      t("approvalStale"),
      failure.requestId
        ? createElement(
            "span",
            null,
            `${common("requestIdLabel")}: `,
            createElement("span", { className: "tabular" }, failure.requestId),
          )
        : undefined,
    );
  // Tell core first so it saves the partial answer; a parked run has no stream to abort.
  return async function stop() {
    const startedAt = revision.current;
    if (runId) {
      try {
        const answer = await stopRun(orgId, runId, locale);
        // A parked request can outlive a new question or an approval continuation.
        if (approvalPending && revision.current !== startedAt) return;
        settleStop(options, runId, answer, locale, staleNotice);
      } catch (err) {
        if (approvalPending && revision.current !== startedAt) return;
        stopError(err, options, staleNotice);
      }
    }
    if (busy) void abort();
  };
}
