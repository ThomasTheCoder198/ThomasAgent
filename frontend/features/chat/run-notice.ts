import type { ApiError } from "@/lib/api/client";
import type { RunSummary } from "@/lib/core/types";
import { ErrorCode, errorDefinitions } from "@/lib/errors/codes.gen";

import { isAttachmentRefusal } from "./send-refusal";

/** What the thread says about the run that did not end in an answer here (W7, 2b-5 I2/I3). */
export type RunNotice =
  | { kind: "stopped"; requestId: string | undefined }
  | { kind: "failed"; code: ErrorCode | undefined; requestId: string | undefined }
  /** D2: the run ended at its per-run cost cap; what it had streamed is saved. */
  | { kind: "runCap"; requestId: string | undefined }
  | { kind: "elsewhere" }
  /** The run is parked on an approval sign: not an error. The composer says what sending a new message does. */
  | { kind: "awaitingApproval" }
  | { kind: "stream"; error: ApiError };

type Input = { lastRun: RunSummary | null; streamError: ApiError | undefined; busy: boolean };

const isCode = (value: string): value is ErrorCode => Object.hasOwn(errorDefinitions, value);
const present = (value: string) => (value === "" ? undefined : value);

/**
 * What this tab's own stream failure says; a refused send is the budget notice's (D1) or, refused for its attachments,
 * the composer's (the draft and chips come back), not the thread's.
 */
function streamNoticeOf(error: ApiError): RunNotice | undefined {
  if (error.code === ErrorCode.BUDGET_DAILY_EXCEEDED || isAttachmentRefusal(error)) return undefined;
  if (error.code === ErrorCode.RUN_BUDGET_EXCEEDED) return { kind: "runCap", requestId: error.requestId };
  return { kind: "stream", error };
}

/** What core's record of the latest run says. A `resumed` run has none: the last run of a chain is its continuation. */
function recordNoticeOf(lastRun: RunSummary): RunNotice | undefined {
  const requestId = present(lastRun.requestId);
  if (lastRun.status === "running") return { kind: "elsewhere" };
  if (lastRun.status === "awaiting_approval") return { kind: "awaitingApproval" };
  if (lastRun.status === "cancelled") return { kind: "stopped", requestId };
  if (lastRun.status !== "failed") return undefined;
  if (lastRun.errorCode === ErrorCode.RUN_BUDGET_EXCEEDED) return { kind: "runCap", requestId };
  return { kind: "failed", code: isCode(lastRun.errorCode) ? lastRun.errorCode : undefined, requestId };
}

/** Core's `lastRun` plus this tab's own stream failure, as the single notice below the thread. */
export function runNoticeOf({ lastRun, streamError, busy }: Input): RunNotice | undefined {
  if (busy) return undefined;
  if (streamError) return streamNoticeOf(streamError);
  return lastRun ? recordNoticeOf(lastRun) : undefined;
}

/**
 * The record Stop leaves behind. Core answers with the row's status right after publishing the stop, before the
 * worker settles it, so `running` means "stop accepted": it reads as stopped, not as a run answering elsewhere.
 */
export function stoppedRunOf(
  status: RunSummary["status"],
  runId: string,
  requestId: string | undefined,
): RunSummary | null {
  if (status === "completed") return null;
  return {
    id: runId,
    status: status === "running" ? "cancelled" : status,
    errorCode: "",
    requestId: requestId ?? "",
  };
}
