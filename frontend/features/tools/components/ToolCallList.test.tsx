import { render, screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { NextIntlClientProvider } from "next-intl";
import { expect, it, vi } from "vitest";
import messages from "@/messages/en.json";
import type { ToolCall } from "@/lib/core/types";
import { ToolCallList } from "./ToolCallList";
vi.mock("@/lib/useNotify", () => ({ useNotify: () => ({ error: vi.fn() }) }));
it("renders empty calls", () => {
  render(
    <NextIntlClientProvider locale="en" messages={messages}>
      <ToolCallList orgId="o1" appId="a1" rows={[]} />
    </NextIntlClientProvider>,
  );
  expect(screen.getByText("No calls yet.")).toBeInTheDocument();
});
it("loads the next cursor and preserves rows on failure", async () => {
  const row: ToolCall = {
    id: "c1",
    at: "2026-11-01T00:00:00Z",
    tool: "app_sample_note",
    status: "denied",
    approvalId: "appr_1",
    durationMs: 0,
    errorCode: "",
    source: "app",
    appVersion: "1.0.0",
    channel: "app",
    runId: null,
  };
  const fetchMore = vi.fn().mockRejectedValue(new Error("offline"));
  render(
    <NextIntlClientProvider locale="en" messages={messages}>
      <ToolCallList orgId="o1" appId="a1" rows={[row]} cursor="c2" fetchMore={fetchMore} />
    </NextIntlClientProvider>,
  );
  expect(screen.getAllByText("Denied").length).toBeGreaterThan(0);
  await userEvent.click(screen.getByRole("button", { name: "Load more" }));
  expect(fetchMore).toHaveBeenCalledWith("c2");
  expect(await screen.findByRole("button", { name: "Retry" })).toBeInTheDocument();
  expect(screen.getAllByText("appr_1").length).toBeGreaterThan(0);
});
