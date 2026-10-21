import { render, screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { NextIntlClientProvider } from "next-intl";
import { describe, expect, it, vi } from "vitest";

import { ApiError } from "@/lib/api/client";
import { ErrorCode } from "@/lib/errors/codes.gen";
import messages from "@/messages/en.json";

import type { RunNotice as Notice } from "../run-notice";
import { RunNotice } from "./RunNotice";

vi.mock("@/components/Orb", () => ({ Orb: () => null }));

function show(notice: Notice) {
  const onRetry = vi.fn();
  render(
    <NextIntlClientProvider locale="en" messages={messages}>
      <RunNotice notice={notice} onRetry={onRetry} />
    </NextIntlClientProvider>,
  );
  return onRetry;
}

describe("RunNotice", () => {
  it("names a stopped run, quotes its request id and offers the retry", async () => {
    const onRetry = show({ kind: "stopped", requestId: "req_abc12345" });
    expect(screen.getByText(messages.chat.stoppedTitle)).toBeVisible();
    expect(screen.getByText("req_abc12345")).toBeVisible();
    await userEvent.click(screen.getByRole("button", { name: messages.chat.regenerate }));
    expect(onRetry).toHaveBeenCalledOnce();
  });

  it("shows a failed run's catalog message after a reload (2b-5 I2)", () => {
    show({ kind: "failed", code: ErrorCode.RUN_INTERRUPTED, requestId: "req_1" });
    expect(screen.getByRole("alert")).toHaveTextContent("The run was interrupted. Please try again.");
    expect(screen.getByText("req_1")).toBeVisible();
  });

  it("shows a streamed error part by its catalog message with the request id (2b-5 I3)", () => {
    const error = new ApiError(ErrorCode.RUN_DEADLINE_EXCEEDED, "x", 504, undefined, "req_77");
    show({ kind: "stream", error });
    expect(screen.getByRole("alert")).toHaveTextContent("The run took too long.");
    expect(screen.getByText("req_77")).toBeVisible();
  });

  it("keeps the plain sentence for a dropped connection", () => {
    show({ kind: "stream", error: new ApiError(ErrorCode.CLIENT_NETWORK_ERROR, "x", 503) });
    expect(screen.getByRole("alert")).toHaveTextContent(messages.chat.streamFailed);
  });

  it("says the answer is being written elsewhere", () => {
    show({ kind: "elsewhere" });
    expect(screen.getByRole("status")).toHaveTextContent(messages.chat.runningElsewhereTitle);
  });
});
