import { describe, expect, it } from "vitest";

import { ApiError } from "@/lib/api/client";
import { ErrorCode } from "@/lib/errors/codes.gen";

import { toolErrorText, toStreamError } from "./stream-error";

describe("toStreamError", () => {
  it("maps a catalog code in the stream's error text to that code", () => {
    const err = toStreamError(new Error("RUN_DEADLINE_EXCEEDED"), "vi");
    expect(err).toBeInstanceOf(ApiError);
    expect(err.code).toBe(ErrorCode.RUN_DEADLINE_EXCEEDED);
  });

  it("carries the request id of the request that started the run", () => {
    const err = toStreamError(new Error("RUN_INTERRUPTED"), "en", "req_9");
    expect(err.code).toBe(ErrorCode.RUN_INTERRUPTED);
    expect(err.status).toBe(503);
    expect(err.requestId).toBe("req_9");
  });

  it("keeps an ApiError as it is and turns anything else into the network error", () => {
    const api = new ApiError(ErrorCode.RUN_ALREADY_ACTIVE, "x", 409);
    expect(toStreamError(api, "vi")).toBe(api);
    expect(toStreamError(new Error("socket hang up"), "vi").code).toBe(ErrorCode.CLIENT_NETWORK_ERROR);
  });

  it("reads core's JSON envelope when the chat POST failed before the stream", () => {
    const body = JSON.stringify({
      error: { code: "RUN_ALREADY_ACTIVE", message: "Đang chạy", requestId: "req_1" },
    });
    const err = toStreamError(new Error(body), "vi");
    expect(err.code).toBe(ErrorCode.RUN_ALREADY_ACTIVE);
    expect(err.requestId).toBe("req_1");
  });

  it("keeps the details of a refusal before the stream (BUDGET_DAILY_EXCEEDED: spent, limit, reset time)", () => {
    const details = { spentUsd: 5.01, limitUsd: 5, resetsAt: "2026-10-25T00:00:00Z" };
    const body = JSON.stringify({
      error: { code: "BUDGET_DAILY_EXCEEDED", message: "x", details, requestId: "r" },
    });
    const err = toStreamError(new Error(body), "vi");
    expect(err.code).toBe(ErrorCode.BUDGET_DAILY_EXCEEDED);
    expect(err.status).toBe(402);
    expect(err.details).toEqual(details);
  });

  it("maps core's 404 before the stream to its catalog message, not a network error (F2c2-1)", () => {
    const body = JSON.stringify({ error: { code: "NOT_FOUND", message: "x", requestId: "req_2" } });
    expect(toStreamError(new Error(body), "vi").code).toBe(ErrorCode.NOT_FOUND);
  });
});

describe("toolErrorText", () => {
  it("shows the catalog message for a code and a plain failure otherwise", () => {
    expect(toolErrorText("RAGX_UNAVAILABLE", "en", "The tool failed.")).toBe(
      "The document service is unavailable. Please try again.",
    );
    expect(toolErrorText("boom", "en", "The tool failed.")).toBe("The tool failed.");
    expect(toolErrorText(undefined, "en", "The tool failed.")).toBe("The tool failed.");
  });
});

describe("prototype keys", () => {
  it("are not catalog codes", () => {
    expect(toStreamError(new Error("toString"), "en").code).toBe(ErrorCode.CLIENT_NETWORK_ERROR);
    expect(toolErrorText("constructor", "en", "The tool failed.")).toBe("The tool failed.");
  });
});
