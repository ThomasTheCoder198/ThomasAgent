import { render, screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { NextIntlClientProvider } from "next-intl";
import { beforeEach, expect, it, vi } from "vitest";
import messages from "@/messages/en.json";
import type { ToolCall } from "@/lib/core/types";
import { ApiError } from "@/lib/api/client";
import { ToolCallList } from "./ToolCallList";
const source = vi.hoisted(() => vi.fn());
vi.mock("../pages", () => ({ toolCallsSource: () => source }));
const call = (n: number): ToolCall => ({
  id: `c${n}`,
  at: "2026-11-01T00:00:00Z",
  tool: `app_sample_note${n}`,
  status: "denied",
  approvalId: `appr_${n}`,
  durationMs: 0,
  errorCode: "",
  source: "app",
  appVersion: "1.0.0",
  channel: "app",
  runId: null,
});
function show() {
  render(
    <NextIntlClientProvider locale="en" messages={messages}>
      <ToolCallList orgId="o1" appId="a1" />
    </NextIntlClientProvider>,
  );
}
beforeEach(() => source.mockReset());
it("renders empty calls", async () => {
  source.mockResolvedValue({ items: [], next: null });
  show();
  expect(await screen.findByText("No calls yet.")).toBeInTheDocument();
});
it("pages calls with Next and Previous and keeps the page when a next page fails", async () => {
  source
    .mockResolvedValueOnce({ items: [1, 2, 3, 4, 5].map(call), next: "c5" })
    .mockRejectedValueOnce(new ApiError("INTERNAL_ERROR", "offline", 503, undefined, "req_calls123"))
    .mockResolvedValueOnce({ items: [call(6)], next: null });
  show();
  expect(await screen.findByText("app_sample_note5")).toBeInTheDocument();
  expect(screen.getAllByText("Denied")).toHaveLength(5);
  await userEvent.click(screen.getByRole("button", { name: "Next page" }));
  expect(await screen.findByRole("alert")).toBeInTheDocument();
  expect(screen.getByRole("alert")).toHaveTextContent("req_calls123");
  expect(screen.getByText("app_sample_note1")).toBeInTheDocument();
  await userEvent.click(screen.getByRole("button", { name: "Retry" }));
  expect(await screen.findByText("app_sample_note6")).toBeInTheDocument();
  expect(screen.queryByText("app_sample_note1")).not.toBeInTheDocument();
  expect(source.mock.calls.map((c) => c[0])).toEqual([null, "c5", "c5"]);
});
