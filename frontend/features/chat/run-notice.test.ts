import { describe, expect, it } from "vitest";

import { ApiError } from "@/lib/api/client";
import { ErrorCode } from "@/lib/errors/codes.gen";
import type { RunSummary } from "@/lib/core/types";

import { runNoticeOf, stoppedRunOf } from "./run-notice";

const run = (over: Partial<RunSummary>): RunSummary => ({
  id: "r1",
  status: "completed",
  errorCode: "",
  requestId: "req_1",
  ...over,
});

describe("runNoticeOf", () => {
  it("says nothing for a finished answer or while a run streams here", () => {
    expect(runNoticeOf({ lastRun: run({}), streamError: undefined, busy: false })).toBeUndefined();
    expect(
      runNoticeOf({ lastRun: run({ status: "cancelled" }), streamError: undefined, busy: true }),
    ).toBeUndefined();
    expect(runNoticeOf({ lastRun: null, streamError: undefined, busy: false })).toBeUndefined();
  });

  it("offers a retry after a run that stopped early (W7), with its request id", () => {
    expect(
      runNoticeOf({ lastRun: run({ status: "cancelled" }), streamError: undefined, busy: false }),
    ).toEqual({
      kind: "stopped",
      requestId: "req_1",
    });
  });

  it("shows a failed run after reload with its catalog code (2b-5 I2)", () => {
    expect(
      runNoticeOf({
        lastRun: run({ status: "failed", errorCode: "RUN_INTERRUPTED" }),
        streamError: undefined,
        busy: false,
      }),
    ).toEqual({ kind: "failed", code: ErrorCode.RUN_INTERRUPTED, requestId: "req_1" });
  });

  it("treats a failure code outside the catalog as a plain failure", () => {
    expect(
      runNoticeOf({
        lastRun: run({ status: "failed", errorCode: "WEIRD" }),
        streamError: undefined,
        busy: false,
      }),
    ).toEqual({ kind: "failed", code: undefined, requestId: "req_1" });
  });

  it("says the answer is being written elsewhere while the run is still running", () => {
    expect(runNoticeOf({ lastRun: run({ status: "running" }), streamError: undefined, busy: false })).toEqual(
      {
        kind: "elsewhere",
      },
    );
  });

  it("prefers the stream error this tab just saw", () => {
    const error = new ApiError(ErrorCode.RUN_DEADLINE_EXCEEDED, "x", 504, undefined, "req_9");
    expect(runNoticeOf({ lastRun: null, streamError: error, busy: false })).toEqual({
      kind: "stream",
      error,
    });
  });
});

describe("run notice for RUN_BUDGET_EXCEEDED, and the daily budget refusal", () => {
  it("names a run stopped at its cost cap, after a reload (RUN_BUDGET_EXCEEDED)", () => {
    expect(
      runNoticeOf({
        lastRun: run({ status: "failed", errorCode: "RUN_BUDGET_EXCEEDED" }),
        streamError: undefined,
        busy: false,
      }),
    ).toEqual({ kind: "runCap", requestId: "req_1" });
  });

  it("names it too when this tab saw the streamed error part", () => {
    const error = new ApiError(ErrorCode.RUN_BUDGET_EXCEEDED, "x", 422, undefined, "req_5");
    expect(runNoticeOf({ lastRun: null, streamError: error, busy: false })).toEqual({
      kind: "runCap",
      requestId: "req_5",
    });
  });

  it("leaves a refused send (BUDGET_DAILY_EXCEEDED) to the budget notice above the composer", () => {
    const error = new ApiError(ErrorCode.BUDGET_DAILY_EXCEEDED, "x", 402, undefined, "req_6");
    expect(runNoticeOf({ lastRun: null, streamError: error, busy: false })).toBeUndefined();
  });

  // The draft and chips go back to the composer and the catalog toast explains it; the thread has no run to describe.
  it.each([
    ErrorCode.ATTACHMENT_NOT_READY,
    ErrorCode.ATTACHMENT_VISION_UNAVAILABLE,
    ErrorCode.ATTACHMENT_LIMIT_REACHED,
    ErrorCode.ATTACHMENT_NOT_FOUND,
  ])("leaves a send refused for its attachments (%s) to the composer", (code) => {
    const error = new ApiError(code, "x", 409, undefined, "req_7");
    expect(runNoticeOf({ lastRun: null, streamError: error, busy: false })).toBeUndefined();
  });
});

describe("run notice for parked runs", () => {
  it("a parked last run is not an error and asks for a decision", () => {
    expect(
      runNoticeOf({
        lastRun: run({ status: "awaiting_approval" }),
        streamError: undefined,
        busy: false,
      }),
    ).toEqual({ kind: "awaitingApproval" });
  });

  it("a resumed run is never the notice source (its continuation is)", () => {
    expect(
      runNoticeOf({ lastRun: run({ status: "resumed" }), streamError: undefined, busy: false }),
    ).toBeUndefined();
  });

  it("says nothing about a parked run while this tab streams", () => {
    expect(
      runNoticeOf({ lastRun: run({ status: "awaiting_approval" }), streamError: undefined, busy: true }),
    ).toBeUndefined();
  });
});

describe("stoppedRunOf", () => {
  it("drops the record when the run had already completed", () => {
    expect(stoppedRunOf("completed", "r1", "req_1")).toBeNull();
  });

  it("reads a stop core has accepted but not yet settled as stopped, never as running elsewhere", () => {
    expect(stoppedRunOf("running", "r1", "req_1")).toEqual({
      id: "r1",
      status: "cancelled",
      errorCode: "",
      requestId: "req_1",
    });
  });

  it("keeps a terminal status core reports", () => {
    expect(stoppedRunOf("failed", "r1", undefined)?.status).toBe("failed");
  });
});

describe("catalog lookup", () => {
  it("does not treat an object prototype key as a catalog code", () => {
    expect(
      runNoticeOf({
        lastRun: run({ status: "failed", errorCode: "constructor" }),
        streamError: undefined,
        busy: false,
      }),
    ).toEqual({ kind: "failed", code: undefined, requestId: "req_1" });
  });
});
