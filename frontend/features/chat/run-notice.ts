import type { ApiError } from "@/lib/api/client";
import type { RunSummary } from "@/lib/core/types";
import { errorDefinitions, type ErrorCode } from "@/lib/errors/codes.gen";

/** What the thread says about the run that did not end in an answer here (W7, 2b-5 I2/I3). */
export type RunNotice =
  | { kind: "stopped"; requestId: string | undefined }
  | { kind: "failed"; code: ErrorCode | undefined; requestId: string | undefined }
  | { kind: "elsewhere" }
  | { kind: "stream"; error: ApiError };

type Input = { lastRun: RunSummary | null; streamError: ApiError | undefined; busy: boolean };

const isCode = (value: string): value is ErrorCode => Object.hasOwn(errorDefinitions, value);
const present = (value: string) => (value === "" ? undefined : value);

/** Core's `lastRun` plus this tab's own stream failure, as the single notice below the thread. */
export function runNoticeOf({ lastRun, streamError, busy }: Input): RunNotice | undefined {
  if (busy) return undefined;
  if (streamError) return { kind: "stream", error: streamError };
  if (!lastRun) return undefined;
  const requestId = present(lastRun.requestId);
  if (lastRun.status === "running") return { kind: "elsewhere" };
  if (lastRun.status === "cancelled") return { kind: "stopped", requestId };
  if (lastRun.status === "failed") {
    return { kind: "failed", code: isCode(lastRun.errorCode) ? lastRun.errorCode : undefined, requestId };
  }
  return undefined;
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
